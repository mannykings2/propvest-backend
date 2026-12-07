// Package crypto is a minimal Ethereum JSON-RPC reader for Sepolia test mode.
//
// It exists for one reason: an incoming on-chain transfer must be VERIFIED by
// us, not trusted from a webhook payload. The watcher reads the chain itself —
// logs to find transfers, receipts to count confirmations — and only then does
// the service credit anything. That is the same "verify, don't trust" shape the
// Paystack deposit path already uses, minus the vendor.
//
// Deliberate boundaries:
//   - Read-only. There is no signing code, no key handling and no
//     github.com/ethereum/go-ethereum dependency.
//   - Only four RPC methods: eth_blockNumber, eth_getLogs,
//     eth_getTransactionReceipt and eth_call (ERC-20 decimals, cached).
//   - Everything else is net/http + encoding/json.
package crypto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// TransferTopic is keccak256("Transfer(address,address,uint256)"), the
	// signature every ERC-20 emits on a transfer.
	TransferTopic = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"

	// DecimalsSelector is the 4-byte selector for ERC-20 decimals().
	DecimalsSelector = "0x313ce567"

	// maxResponseBytes caps how much of an RPC response we are willing to read.
	// getLogs over a wide range can be large; anything beyond this is a sign
	// the range (not the node) is the problem.
	maxResponseBytes = 8 << 20
)

// ErrNotFound means the node answered successfully but has nothing for the
// query — e.g. a transaction receipt for a block that a reorg removed.
var ErrNotFound = errors.New("crypto: not found on chain")

// Client talks to one Sepolia JSON-RPC endpoint.
type Client struct {
	rpcURL string
	http   *http.Client

	mu       sync.Mutex
	nextID   int64
	decimals map[string]int // token contract -> decimals (immutable per token)
}

// NewClient builds a client for rpcURL. An empty URL yields a client that
// reports itself as disabled rather than failing at construction (the API and
// worker both start with CRYPTO_ENABLED=false).
func NewClient(rpcURL string) *Client {
	return &Client{
		rpcURL:   strings.TrimSpace(rpcURL),
		http:     &http.Client{Timeout: 20 * time.Second},
		decimals: make(map[string]int),
	}
}

// Enabled reports whether a usable endpoint was configured.
func (c *Client) Enabled() bool {
	return c != nil && c.rpcURL != ""
}

// HeadBlock returns the latest block number.
func (c *Client) HeadBlock(ctx context.Context) (int64, error) {
	var raw string
	if err := c.call(ctx, "eth_blockNumber", []any{}, &raw); err != nil {
		return 0, err
	}
	return ParseQuantity(raw)
}

// TransferLog is a decoded ERC-20 Transfer event.
type TransferLog struct {
	TxHash      string   `json:"tx_hash"`
	LogIndex    int      `json:"log_index"`
	BlockNumber int64    `json:"block_number"`
	Contract    string   `json:"contract"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Amount      *big.Int `json:"-"`
	// AmountUnits is Amount as a base-10 string (JSON-friendly).
	AmountUnits string `json:"amount_units"`
	Removed     bool   `json:"removed"`
}

// TransferLogs returns every ERC-20 Transfer event sent TO toAddress in
// [fromBlock, toBlock], whichever token contract emitted it.
//
// The contract is deliberately NOT filtered here: a transfer of a token we do
// not accept must still be recorded (as `ignored`) so support can answer "I sent
// coins and nothing happened" with the actual reason instead of silence. The
// whitelist decision is the service's, not the reader's.
func (c *Client) TransferLogs(ctx context.Context, fromBlock, toBlock int64, toAddress string) ([]TransferLog, error) {
	if toBlock < fromBlock {
		return nil, nil
	}
	topicTo, err := AddressTopic(toAddress)
	if err != nil {
		return nil, err
	}

	filter := map[string]any{
		"fromBlock": HexQuantity(fromBlock),
		"toBlock":   HexQuantity(toBlock),
		// [Transfer, any-from, toAddress]
		"topics": []any{TransferTopic, nil, topicTo},
	}

	var raw []rawLog
	if err := c.call(ctx, "eth_getLogs", []any{filter}, &raw); err != nil {
		return nil, err
	}

	out := make([]TransferLog, 0, len(raw))
	for _, l := range raw {
		decoded, ok := decodeTransferLog(l)
		if !ok {
			continue
		}
		out = append(out, decoded)
	}
	return out, nil
}

// Receipt is the subset of a transaction receipt the watcher needs.
type Receipt struct {
	TxHash      string
	BlockNumber int64
	// Status is the raw "0x1"/"0x0" value; "0x1" means the transaction did not revert.
	Status string
	Logs   []TransferLog
}

// TransactionReceipt fetches a receipt, returning ErrNotFound when the node has
// no receipt for the hash (a reorged-out block looks exactly like this).
func (c *Client) TransactionReceipt(ctx context.Context, txHash string) (*Receipt, error) {
	var raw *rawReceipt
	if err := c.call(ctx, "eth_getTransactionReceipt", []any{txHash}, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, ErrNotFound
	}

	block, err := ParseQuantity(raw.BlockNumber)
	if err != nil {
		return nil, fmt.Errorf("crypto: receipt %s block number: %w", txHash, err)
	}

	receipt := &Receipt{
		TxHash:      raw.TransactionHash,
		BlockNumber: block,
		Status:      raw.Status,
		Logs:        make([]TransferLog, 0, len(raw.Logs)),
	}
	for _, l := range raw.Logs {
		if decoded, ok := decodeTransferLog(l); ok {
			receipt.Logs = append(receipt.Logs, decoded)
		}
	}
	return receipt, nil
}

// ERC20Decimals reads (and caches) a token's decimals. A token whose decimals
// differ from the configured value would silently change every credited amount,
// so callers compare this against the configured expectation.
func (c *Client) ERC20Decimals(ctx context.Context, token string) (int, error) {
	key := strings.ToLower(token)

	c.mu.Lock()
	cached, ok := c.decimals[key]
	c.mu.Unlock()
	if ok {
		return cached, nil
	}

	var result string
	call := map[string]any{"to": token, "data": DecimalsSelector}
	if err := c.call(ctx, "eth_call", []any{call, "latest"}, &result); err != nil {
		return 0, err
	}
	if len(result) <= 2 {
		return 0, fmt.Errorf("crypto: %s returned no decimals (not an ERC-20?)", token)
	}
	value, err := strconv.ParseInt(strings.TrimPrefix(result, "0x"), 16, 32)
	if err != nil {
		return 0, fmt.Errorf("crypto: %s decimals %q: %w", token, result, err)
	}
	if value < 0 || value > 36 {
		return 0, fmt.Errorf("crypto: %s reports an implausible %d decimals", token, value)
	}

	c.mu.Lock()
	c.decimals[key] = int(value)
	c.mu.Unlock()
	return int(value), nil
}

// ── JSON-RPC plumbing ──────────────────────────────────────────────────────

type rawLog struct {
	Address         string   `json:"address"`
	Topics          []string `json:"topics"`
	Data            string   `json:"data"`
	BlockNumber     string   `json:"blockNumber"`
	TransactionHash string   `json:"transactionHash"`
	LogIndex        string   `json:"logIndex"`
	Removed         bool     `json:"removed"`
}

type rawReceipt struct {
	TransactionHash string   `json:"transactionHash"`
	BlockNumber     string   `json:"blockNumber"`
	Status          string   `json:"status"`
	Logs            []rawLog `json:"logs"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	if !c.Enabled() {
		return errors.New("crypto: no RPC endpoint configured")
	}

	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.mu.Unlock()

	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return fmt.Errorf("crypto: encode %s: %w", method, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.rpcURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("crypto: build %s request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("crypto: %s: %w", method, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("crypto: read %s response: %w", method, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("crypto: %s: http %d: %s", method, resp.StatusCode, truncate(string(body), 200))
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("crypto: decode %s response: %w", method, err)
	}
	if envelope.Error != nil {
		return fmt.Errorf("crypto: %s: rpc %d: %s", method, envelope.Error.Code, envelope.Error.Message)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(envelope.Result, out); err != nil {
		return fmt.Errorf("crypto: decode %s result: %w", method, err)
	}
	return nil
}

// ── decoding helpers (also unit-tested directly) ───────────────────────────

// decodeTransferLog converts a raw log into a TransferLog, rejecting anything
// that is not a well-formed ERC-20 Transfer.
func decodeTransferLog(l rawLog) (TransferLog, bool) {
	if len(l.Topics) < 3 {
		return TransferLog{}, false
	}
	if !strings.EqualFold(l.Topics[0], TransferTopic) {
		return TransferLog{}, false
	}

	block, err := ParseQuantity(l.BlockNumber)
	if err != nil {
		return TransferLog{}, false
	}
	logIndex, err := ParseQuantity(l.LogIndex)
	if err != nil {
		return TransferLog{}, false
	}
	amount, ok := parseUint256(l.Data)
	if !ok {
		return TransferLog{}, false
	}

	from, ok := addressFromTopic(l.Topics[1])
	if !ok {
		return TransferLog{}, false
	}
	to, ok := addressFromTopic(l.Topics[2])
	if !ok {
		return TransferLog{}, false
	}

	return TransferLog{
		TxHash:      l.TransactionHash,
		LogIndex:    int(logIndex),
		BlockNumber: block,
		Contract:    l.Address,
		From:        from,
		To:          to,
		Amount:      amount,
		AmountUnits: amount.String(),
		Removed:     l.Removed,
	}, true
}

// ParseQuantity decodes a JSON-RPC hex quantity ("0x1a") into an int64.
func ParseQuantity(value string) (int64, error) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(value), "0x")
	if trimmed == "" {
		return 0, fmt.Errorf("crypto: empty quantity")
	}
	n, err := strconv.ParseInt(trimmed, 16, 64)
	if err != nil {
		return 0, fmt.Errorf("crypto: quantity %q: %w", value, err)
	}
	return n, nil
}

// HexQuantity encodes an int64 as a JSON-RPC hex quantity.
func HexQuantity(n int64) string {
	return "0x" + strconv.FormatInt(n, 16)
}

// AddressTopic left-pads an address to a 32-byte topic (12 zero bytes + the
// 20 address bytes) so it can filter `to` in eth_getLogs.
func AddressTopic(address string) (string, error) {
	hexAddr := strings.TrimPrefix(strings.TrimSpace(address), "0x")
	if len(hexAddr) != 40 || !isHex(hexAddr) {
		return "", fmt.Errorf("crypto: %q is not a 20-byte address", address)
	}
	return "0x" + strings.Repeat("0", 24) + strings.ToLower(hexAddr), nil
}

// addressFromTopic reads the 20-byte address out of an indexed topic.
func addressFromTopic(topic string) (string, bool) {
	hexAddr := strings.TrimPrefix(strings.TrimSpace(topic), "0x")
	if len(hexAddr) != 64 || !isHex(hexAddr) {
		return "", false
	}
	addr := hexAddr[24:]
	if addr == strings.Repeat("0", 40) {
		// A zero address cannot be the recipient of a real deposit; the logs
		// still decode (mint/burn transfers use it) so we keep them but the
		// service will never match them to a user.
		return "0x" + addr, true
	}
	return "0x" + addr, true
}

// parseUint256 reads a 32-byte ABI uint256 ("0x" + 64 hex chars).
func parseUint256(data string) (*big.Int, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(data), "0x")
	if len(trimmed) > 64 || trimmed == "" || !isHex(trimmed) {
		return nil, false
	}
	n, ok := new(big.Int).SetString(trimmed, 16)
	if !ok {
		return nil, false
	}
	return n, true
}

func isHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// ── amount conversion ──────────────────────────────────────────────────────

// FormatUnits renders base units as a decimal string at the given precision,
// trimming trailing zeros (1_500_000 at 6 dp -> "1.5"). The database stores the
// same value in NUMERIC(38,6), so this is the display side only.
func FormatUnits(units *big.Int, decimals int) string {
	if units == nil {
		return "0"
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)

	whole := new(big.Int)
	frac := new(big.Int)
	whole.QuoRem(units, scale, frac)
	if frac.Sign() == 0 {
		return whole.String()
	}

	fractional := frac.String()
	if pad := decimals - len(fractional); pad > 0 {
		fractional = strings.Repeat("0", pad) + fractional
	}
	fractional = strings.TrimRight(fractional, "0")
	return whole.String() + "." + fractional
}

// KoboFromUnits converts token base units to kobo at a fixed peg:
//
//	kobo = units * koboPerWholeUnit / 10^decimals
//
// Integer division truncates, which is the safe direction (we never credit more
// than the transfer is worth at the peg). Returns 0 for non-positive input, and
// math.MaxInt64 if a transfer is absurdly large.
func KoboFromUnits(units *big.Int, decimals int, koboPerWholeUnit int64) int64 {
	if units == nil || units.Sign() <= 0 || koboPerWholeUnit <= 0 || decimals < 0 {
		return 0
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)

	numerator := new(big.Int).Mul(units, big.NewInt(koboPerWholeUnit))
	numerator.Quo(numerator, scale)

	if !numerator.IsInt64() {
		return int64(^uint64(0) >> 1)
	}
	return numerator.Int64()
}
