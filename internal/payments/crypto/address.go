package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/sha3"
)

// DeriveAddress produces the receive-only address for one user on one network.
//
// HOW: HMAC-SHA256(secret, network + "|" + userID) gives 32 bytes; the address
// is the first 20 of them. That is deterministic, so the same user always gets
// the same address even if the address row is ever lost, and two users can never
// collide (different messages into a keyed hash).
//
// WHAT IT IS NOT: these 20 bytes are not the hash of a public key we hold. We
// never derive or store a private key — receiving an ERC-20 needs only the
// address, and Sepolia test funds are worth nothing. Anything sent here is
// unspendable by design, which is exactly the property we want from a testnet
// deposit address.
func DeriveAddress(secret, network string, userID uuid.UUID) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.ToLower(network) + "|" + userID.String()))
	sum := mac.Sum(nil)
	return Checksum("0x" + hexEncode(sum[:20]))
}

// Checksum applies EIP-55 mixed-case checksumming, which is what wallets and
// explorers expect to see. A wrong-case address is rejected by some UIs, so we
// always emit the canonical form.
func Checksum(address string) string {
	hexAddr := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(address), "0x"))
	if len(hexAddr) != 40 || !isHex(hexAddr) {
		return address
	}

	hasher := sha3.NewLegacyKeccak256()
	hasher.Write([]byte(hexAddr))
	digest := hasher.Sum(nil)

	out := []byte(hexAddr)
	for i, c := range out {
		if c >= '0' && c <= '9' {
			continue
		}
		nibble := digest[i/2]
		if i%2 == 0 {
			nibble >>= 4
		} else {
			nibble &= 0x0f
		}
		if nibble >= 8 {
			out[i] = c - ('a' - 'A') // uppercase the letter
		}
	}
	return "0x" + string(out)
}

const hexDigits = "0123456789abcdef"

func hexEncode(b []byte) string {
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hexDigits[v>>4]
		out[i*2+1] = hexDigits[v&0x0f]
	}
	return string(out)
}
