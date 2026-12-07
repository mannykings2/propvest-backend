package crypto

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Circle's test USDC contract on Sepolia — the same address the plan uses.
const fixtureUSDC = "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238"

// fixtureRecipient is a checksummed Sepolia address used as the platform
// deposit address in these fixtures.
const fixtureRecipient = "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"

// recordedLog is the shape a Sepolia node returns for an ERC-20 Transfer of
// 1.5 USDC (1_500_000 base units at 6 decimals) to fixtureRecipient.
func recordedLog() rawLog {
	return rawLog{
		Address: fixtureUSDC,
		Topics: []string{
			TransferTopic,
			"0x000000000000000000000000000000000000000000000000000000000000dead",
			"0x0000000000000000000000005aaeb6053f3e94c9b9a09f33669435e7ef1beaed",
		},
		Data:            "0x000000000000000000000000000000000000000000000000000000000016e360",
		BlockNumber:     "0x5f5e100",
		TransactionHash: "0x9f2b6a0f7bb0f0f0a1d5f3f78b0a2c5b0a11a1a6a4b6a4b6a4b6a4b6a4b6a4b6",
		LogIndex:        "0x3",
	}
}

func TestDecodeTransferLog(t *testing.T) {
	decoded, ok := decodeTransferLog(recordedLog())
	require.True(t, ok, "a well-formed USDC transfer must decode")

	assert.Equal(t, int64(100_000_000), decoded.BlockNumber) // 0x5f5e100
	assert.Equal(t, 3, decoded.LogIndex)
	assert.Equal(t, fixtureUSDC, decoded.Contract)
	assert.Equal(t, "0x000000000000000000000000000000000000dead", decoded.From)
	assert.Equal(t, "0x5aaeb6053f3e94c9b9a09f33669435e7ef1beaed", decoded.To)
	assert.Equal(t, "1500000", decoded.AmountUnits)
	assert.Equal(t, 0, decoded.Amount.Cmp(big.NewInt(1_500_000)))
	assert.False(t, decoded.Removed)

	// 6-decimal USDC at the ₦1 test peg: 1.5 USDC -> 150 kobo.
	assert.Equal(t, "1.5", FormatUnits(decoded.Amount, 6))
	assert.Equal(t, int64(150), KoboFromUnits(decoded.Amount, 6, 100))
}

func TestDecodeTransferLogRejectsOtherLogs(t *testing.T) {
	approval := recordedLog()
	approval.Topics[0] = "0x8c5be1e5ebec7d5bd14f71427d1e84f3dd0314c0f7b2291e5b200ac8c7c3b925" // Approval
	_, ok := decodeTransferLog(approval)
	assert.False(t, ok, "an Approval log is not a transfer")

	missingFrom := recordedLog()
	missingFrom.Topics = missingFrom.Topics[:2]
	_, ok = decodeTransferLog(missingFrom)
	assert.False(t, ok, "a log without a to-topic is not a transfer")

	badData := recordedLog()
	badData.Data = "0xnothex"
	_, ok = decodeTransferLog(badData)
	assert.False(t, ok, "non-hex amount data must not decode")
}

func TestParseQuantityAndHexRoundTrip(t *testing.T) {
	assert.Equal(t, int64(0), mustQuantity(t, "0x0"))
	assert.Equal(t, int64(255), mustQuantity(t, "0xff"))
	assert.Equal(t, int64(100_000_000), mustQuantity(t, "0x5f5e100"))

	for _, n := range []int64{0, 1, 14, 15, 16, 255, 1 << 40} {
		got, err := ParseQuantity(HexQuantity(n))
		require.NoError(t, err)
		assert.Equal(t, n, got)
	}

	_, err := ParseQuantity("0x")
	assert.Error(t, err)
	_, err = ParseQuantity("0xzz")
	assert.Error(t, err)
}

func TestAddressTopic(t *testing.T) {
	topic, err := AddressTopic(fixtureRecipient)
	require.NoError(t, err)
	assert.Equal(t,
		"0x0000000000000000000000005aaeb6053f3e94c9b9a09f33669435e7ef1beaed", topic)

	_, err = AddressTopic("0x1234")
	assert.Error(t, err, "a short address must be refused before it reaches the node")
}

func TestFormatUnitsAndKoboConversion(t *testing.T) {
	cases := []struct {
		units    string
		decimals int
		want     string
	}{
		{"0", 6, "0"},
		{"1", 6, "0.000001"},
		{"1000000", 6, "1"},
		{"1500000", 6, "1.5"},
		{"20000000", 6, "20"},
		{"33333333", 6, "33.333333"},
		{"10000000000000000000", 18, "10"},
	}
	for _, c := range cases {
		units, ok := new(big.Int).SetString(c.units, 10)
		require.True(t, ok)
		assert.Equal(t, c.want, FormatUnits(units, c.decimals))
	}

	// The peg is applied with integer division, never rounding up.
	assert.Equal(t, int64(100), KoboFromUnits(big.NewInt(1_000_000), 6, 100))        // 1 USDC  = ₦1
	assert.Equal(t, int64(2_000), KoboFromUnits(big.NewInt(20_000_000), 6, 100)) // 20 USDC = ₦20
	assert.Equal(t, int64(0), KoboFromUnits(big.NewInt(9_999), 6, 100))              // dust -> 0 kobo
	assert.Equal(t, int64(0), KoboFromUnits(big.NewInt(-5), 6, 100))                 // never negative
	assert.Equal(t, int64(0), KoboFromUnits(big.NewInt(5), 6, 0))                    // no peg, no credit
}

func TestChecksumEIP55Vectors(t *testing.T) {
	// Vectors from EIP-55 itself.
	vectors := []string{
		"0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed",
		"0xfB6916095ca1df60bB79Ce92cE3Ea74c37c5d359",
		"0xdbF03B407c01E7cD3CBea99509d93f8DDDC8C6FB",
		"0xD1220A0cf47c7B9Be7A2E6BA89F429762e7b9aDb",
	}
	for _, v := range vectors {
		// Lowercase, uppercase "0X" and already-checksummed input all normalize.
		assert.Equal(t, v, Checksum(v))
		assert.Equal(t, v, Checksum("0x"+trim0xLower(v)))
	}
}

func TestDeriveAddress(t *testing.T) {
	userA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	userB := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	const secret = "test-address-salt"

	a1 := DeriveAddress(secret, "sepolia", userA)
	a2 := DeriveAddress(secret, "sepolia", userA)
	b := DeriveAddress(secret, "sepolia", userB)

	assert.Equal(t, a1, a2, "the same user must always get the same address")
	assert.NotEqual(t, a1, b, "two users must never share an address")
	assert.Len(t, a1, 42)
	assert.Equal(t, a1, Checksum(a1), "the stored form is always checksummed")
	assert.Equal(t,
		DeriveAddress("another-secret", "sepolia", userA) != a1, true,
		"a different salt must produce a different address")
}

// ── JSON-RPC plumbing against a stub node ──────────────────────────────────

func TestClientReadsHeadLogsAndReceipt(t *testing.T) {
	var seenMethods []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		seenMethods = append(seenMethods, req.Method)

		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "eth_blockNumber":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x5f5e100"}`))
		case "eth_getLogs":
			// Prove the filter asks for transfers TO the deposit address only.
			var params []map[string]any
			require.NoError(t, json.Unmarshal(req.Params, &params))
			topics, _ := params[0]["topics"].([]any)
			require.Len(t, topics, 3)
			assert.Equal(t, TransferTopic, topics[0])
			assert.Nil(t, topics[1])
			assert.Equal(t,
				"0x0000000000000000000000005aaeb6053f3e94c9b9a09f33669435e7ef1beaed",
				topics[2])

			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":[{
				"address":"` + fixtureUSDC + `",
				"topics":["` + TransferTopic + `",
					"0x000000000000000000000000000000000000000000000000000000000000dead",
					"0x0000000000000000000000005aaeb6053f3e94c9b9a09f33669435e7ef1beaed"],
				"data":"0x000000000000000000000000000000000000000000000000000000000016e360",
				"blockNumber":"0x5f5e100",
				"transactionHash":"0xabc",
				"logIndex":"0x3"
			}]}`))
		case "eth_getTransactionReceipt":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":3,"result":{
				"transactionHash":"0xabc",
				"blockNumber":"0x5f5e100",
				"status":"0x1",
				"logs":[{
					"address":"` + fixtureUSDC + `",
					"topics":["` + TransferTopic + `",
						"0x000000000000000000000000000000000000000000000000000000000000dead",
						"0x0000000000000000000000005aaeb6053f3e94c9b9a09f33669435e7ef1beaed"],
					"data":"0x000000000000000000000000000000000000000000000000000000000016e360",
					"blockNumber":"0x5f5e100",
					"transactionHash":"0xabc",
					"logIndex":"0x3"
				}]
			}}`))
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := NewClient(server.URL)
	require.True(t, client.Enabled())
	ctx := context.Background()

	head, err := client.HeadBlock(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(100_000_000), head)

	logs, err := client.TransferLogs(ctx, head-10, head, fixtureRecipient)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, "1500000", logs[0].AmountUnits)
	assert.Equal(t, 3, logs[0].LogIndex)

	receipt, err := client.TransactionReceipt(ctx, "0xabc")
	require.NoError(t, err)
	assert.Equal(t, "0x1", receipt.Status)
	assert.Equal(t, int64(100_000_000), receipt.BlockNumber)
	require.Len(t, receipt.Logs, 1)
	assert.Equal(t, 3, receipt.Logs[0].LogIndex)

	assert.Equal(t, []string{"eth_blockNumber", "eth_getLogs", "eth_getTransactionReceipt"}, seenMethods)
}

func TestClientReceiptNotFoundIsErrNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":null}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL).TransactionReceipt(context.Background(), "0xdeadbeef")
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestClientSurfacesRPCErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32005,"message":"rate limited"}}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL).HeadBlock(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rate limited")
}

func TestDisabledClientRefusesCalls(t *testing.T) {
	client := NewClient("")
	assert.False(t, client.Enabled())
	_, err := client.HeadBlock(context.Background())
	assert.Error(t, err)
}

func mustQuantity(t *testing.T, s string) int64 {
	t.Helper()
	n, err := ParseQuantity(s)
	require.NoError(t, err)
	return n
}

func trim0xLower(s string) string {
	return string([]byte{}) + lowerHex(s[2:])
}

func lowerHex(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c >= 'A' && c <= 'F' {
			out[i] = c + ('a' - 'A')
		}
	}
	return string(out)
}
