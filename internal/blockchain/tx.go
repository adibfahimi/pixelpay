package blockchain

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	// SignatureLength is the length in bytes of a recoverable ECDSA signature.
	SignatureLength = 65

	// HashLength is the length in bytes of a Keccak-256 hash.
	HashLength = 32
)

var addressRegex = regexp.MustCompile("^0x[0-9a-fA-F]{40}$")

// NormalizeAddress returns the canonical representation used for hashing and
// ledger accounting. Ethereum addresses are case-insensitive; the mixed-case
// form is only a checksum for display.
func NormalizeAddress(address string) string {
	return strings.ToLower(address)
}

// AddressesEqual reports whether two address strings refer to the same account.
func AddressesEqual(a string, b string) bool {
	return NormalizeAddress(a) == NormalizeAddress(b)
}

// NowTimestamp returns a transaction timestamp with nanosecond precision.
// Seconds are not enough to distinguish two otherwise identical payments, so
// using nanoseconds here avoids otherwise valid transactions colliding.
func NowTimestamp() int64 {
	return time.Now().UnixNano()
}

// NewNonce returns a random non-zero 64-bit transaction nonce.
func NewNonce() uint64 {
	var buffer [8]byte

	for {
		if _, err := rand.Read(buffer[:]); err != nil {
			panic(fmt.Sprintf("failed to generate nonce: %v", err))
		}

		nonce := binary.BigEndian.Uint64(buffer[:])
		if nonce != 0 {
			return nonce
		}
	}
}

// CalculateTxHash returns the canonical hash of a transaction. Each string
// field is length prefixed so that concatenating different values can never
// produce the same payload.
func CalculateTxHash(tx *pb.Tx) string {
	from := NormalizeAddress(tx.FromAddress)
	to := NormalizeAddress(tx.ToAddress)

	payload := fmt.Sprintf("%s|%d:%s|%d:%s|%d|%d|%d|%d",
		config.ChainID,
		len(from), from,
		len(to), to,
		tx.Amount, tx.Timestamp, tx.Nonce, tx.Fee,
	)

	return crypto.Keccak256Hash([]byte(payload)).Hex()
}

// IsCoinbaseTx reports whether a transaction is the reward transaction created
// by a miner. Coinbase transactions have no sender and no signature.
func IsCoinbaseTx(tx *pb.Tx) bool {
	return tx.FromAddress == "" && tx.Signature == ""
}

// IsValidCoinbaseTx validates the structure of a coinbase transaction. The
// reward amount is checked by the node against its current mining reward.
func IsValidCoinbaseTx(tx *pb.Tx) error {
	if !IsCoinbaseTx(tx) {
		return fmt.Errorf("invalid coinbase transaction: sender or signature is set")
	}

	if !IsValidAddress(tx.ToAddress) {
		return fmt.Errorf("invalid coinbase transaction: to address is invalid")
	}

	if tx.Amount <= 0 {
		return fmt.Errorf("invalid coinbase transaction: amount is invalid")
	}

	if tx.Timestamp <= 0 {
		return fmt.Errorf("invalid coinbase transaction: timestamp is invalid")
	}

	if tx.Fee != 0 {
		return fmt.Errorf("invalid coinbase transaction: fee must be zero")
	}

	if tx.Hash == "" {
		return fmt.Errorf("invalid coinbase transaction: hash is empty")
	}

	if tx.Hash != CalculateTxHash(tx) {
		return fmt.Errorf("invalid coinbase transaction: hash is invalid")
	}

	return nil
}

// IsValidTx validates a transaction and verifies that it was signed by the
// owner of the from address.
func IsValidTx(tx *pb.Tx) error {
	if tx.FromAddress == "" {
		return fmt.Errorf("invalid transaction: from address is empty")
	}

	if !IsValidAddress(tx.FromAddress) {
		return fmt.Errorf("invalid transaction: from address is invalid")
	}

	if tx.ToAddress == "" {
		return fmt.Errorf("invalid transaction: to address is empty")
	}

	if !IsValidAddress(tx.ToAddress) {
		return fmt.Errorf("invalid transaction: to address is invalid")
	}

	if tx.Amount <= 0 {
		return fmt.Errorf("invalid transaction: amount is invalid")
	}

	if tx.Nonce == 0 {
		return fmt.Errorf("invalid transaction: nonce is invalid")
	}

	if tx.Fee < config.MinTxFee {
		return fmt.Errorf("invalid transaction: fee is too low")
	}

	if tx.Signature == "" {
		return fmt.Errorf("invalid transaction: signature is empty")
	}

	signature, err := hexutil.Decode(tx.Signature)
	if err != nil || len(signature) != SignatureLength {
		return fmt.Errorf("invalid transaction: signature is malformed")
	}

	if tx.Hash == "" {
		return fmt.Errorf("invalid transaction: hash is empty")
	}

	if tx.Timestamp <= 0 {
		return fmt.Errorf("invalid transaction: timestamp is invalid")
	}

	if tx.Hash != CalculateTxHash(tx) {
		return fmt.Errorf("invalid transaction: hash is invalid")
	}

	if err := VerifyTxSignature(tx); err != nil {
		return fmt.Errorf("invalid transaction: %v", err)
	}

	return nil
}

// VerifyTxSignature recovers the public key from the transaction signature and
// checks that it belongs to the from address. This is the same scheme Ethereum
// uses and prevents an attacker from spending somebody else's funds.
func VerifyTxSignature(tx *pb.Tx) error {
	if !IsValidAddress(tx.FromAddress) {
		return fmt.Errorf("failed to verify signature: from address is invalid")
	}

	signatureBytes, err := hexutil.Decode(tx.Signature)
	if err != nil {
		return fmt.Errorf("failed to decode signature: %v", err)
	}

	if len(signatureBytes) != SignatureLength {
		return fmt.Errorf("failed to verify signature: signature must be %d bytes", SignatureLength)
	}

	hashBytes, err := hexutil.Decode(tx.Hash)
	if err != nil {
		return fmt.Errorf("failed to decode hash: %v", err)
	}

	if len(hashBytes) != HashLength {
		return fmt.Errorf("failed to verify signature: hash must be %d bytes", HashLength)
	}

	publicKey, err := crypto.SigToPub(hashBytes, signatureBytes)
	if err != nil {
		return fmt.Errorf("failed to recover public key: %v", err)
	}

	signer := crypto.PubkeyToAddress(*publicKey).Hex()
	if !AddressesEqual(signer, tx.FromAddress) {
		return fmt.Errorf("invalid signature: signer does not match from address")
	}

	return nil
}

// IsValidAddress reports whether address is a 20-byte hex encoded address.
func IsValidAddress(address string) bool {
	return addressRegex.MatchString(address)
}
