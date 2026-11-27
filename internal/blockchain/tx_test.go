package blockchain_test

import (
	"crypto/ecdsa"
	"strings"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"google.golang.org/protobuf/proto"
)

func newKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	return key, crypto.PubkeyToAddress(key.PublicKey).Hex()
}

func newSignedTx(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64) *pb.Tx {
	return newSignedTxAt(t, key, from, to, amount, blockchain.NowTimestamp())
}

func newSignedTxAt(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64, timestamp int64) *pb.Tx {
	t.Helper()

	tx := &pb.Tx{
		FromAddress: from,
		ToAddress:   to,
		Amount:      amount,
		Timestamp:   timestamp,
		Nonce:       blockchain.NewNonce(),
		Fee:         config.MinTxFee,
	}
	tx.Hash = blockchain.CalculateTxHash(tx)

	signature, err := crypto.Sign(hexutil.MustDecode(tx.Hash), key)
	if err != nil {
		t.Fatalf("failed to sign tx: %v", err)
	}

	tx.Signature = hexutil.Encode(signature)

	return tx
}

func TestIsValidTx(t *testing.T) {
	key, from := newKey(t)
	_, to := newKey(t)

	tx := newSignedTx(t, key, from, to, 10)

	if err := blockchain.IsValidTx(tx); err != nil {
		t.Fatalf("expected valid tx, got: %v", err)
	}

	// Changing the amount after signing must invalidate the hash.
	tampered := proto.Clone(tx).(*pb.Tx)
	tampered.Amount = 1000
	if err := blockchain.IsValidTx(tampered); err == nil {
		t.Fatal("expected tampered tx to be invalid")
	}

	// Signing with a different key must not authorize the from address.
	otherKey, _ := newKey(t)
	otherTx := newSignedTx(t, otherKey, from, to, 10)
	if err := blockchain.VerifyTxSignature(otherTx); err == nil {
		t.Fatal("expected signature from a different key to be rejected")
	}

	// A malformed signature must be rejected.
	malformed := proto.Clone(tx).(*pb.Tx)
	malformed.Signature = "0x1234"
	if err := blockchain.IsValidTx(malformed); err == nil {
		t.Fatal("expected malformed signature to be rejected")
	}

	// An invalid recipient must be rejected.
	invalidTo := proto.Clone(tx).(*pb.Tx)
	invalidTo.ToAddress = "0x123"
	invalidTo.Hash = blockchain.CalculateTxHash(invalidTo)
	if err := blockchain.IsValidTx(invalidTo); err == nil {
		t.Fatal("expected invalid to address to be rejected")
	}
}

func TestIsValidCoinbaseTx(t *testing.T) {
	_, to := newKey(t)

	tx := &pb.Tx{
		ToAddress: to,
		Amount:    50,
		Timestamp: blockchain.NowTimestamp(),
		Nonce:     blockchain.NewNonce(),
	}
	tx.Hash = blockchain.CalculateTxHash(tx)

	if err := blockchain.IsValidCoinbaseTx(tx); err != nil {
		t.Fatalf("expected valid coinbase tx, got: %v", err)
	}

	if !blockchain.IsCoinbaseTx(tx) {
		t.Fatal("expected tx to be recognized as coinbase")
	}

	tampered := proto.Clone(tx).(*pb.Tx)
	tampered.Amount = 5000
	if err := blockchain.IsValidCoinbaseTx(tampered); err == nil {
		t.Fatal("expected coinbase with invalid hash to be rejected")
	}

	withSender := proto.Clone(tx).(*pb.Tx)
	withSender.FromAddress = to
	if blockchain.IsCoinbaseTx(withSender) {
		t.Fatal("expected tx with a sender not to be coinbase")
	}
}

func TestCalculateTxHashIsCaseInsensitive(t *testing.T) {
	_, address := newKey(t)

	lower := "0x" + strings.ToLower(address[2:])
	upper := "0x" + strings.ToUpper(address[2:])

	base := &pb.Tx{FromAddress: address, ToAddress: lower, Amount: 10, Timestamp: 123, Nonce: 42, Fee: 1}
	lowerTx := &pb.Tx{FromAddress: lower, ToAddress: upper, Amount: 10, Timestamp: 123, Nonce: 42, Fee: 1}
	upperTx := &pb.Tx{FromAddress: upper, ToAddress: address, Amount: 10, Timestamp: 123, Nonce: 42, Fee: 1}

	hash := blockchain.CalculateTxHash(base)
	if got := blockchain.CalculateTxHash(lowerTx); got != hash {
		t.Fatalf("lowercase hash %s does not match %s", got, hash)
	}
	if got := blockchain.CalculateTxHash(upperTx); got != hash {
		t.Fatalf("uppercase hash %s does not match %s", got, hash)
	}
}

func TestTransactionTimestampIsPartOfHash(t *testing.T) {
	_, from := newKey(t)
	_, to := newKey(t)

	first := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 100, Nonce: 1, Fee: 1}
	second := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 101, Nonce: 1, Fee: 1}
	third := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 100, Nonce: 2, Fee: 1}

	if blockchain.CalculateTxHash(first) == blockchain.CalculateTxHash(second) {
		t.Fatal("expected timestamps to produce different transaction hashes")
	}

	if blockchain.CalculateTxHash(first) == blockchain.CalculateTxHash(third) {
		t.Fatal("expected nonces to produce different transaction hashes")
	}
}

func TestIsValidTxRejectsZeroNonce(t *testing.T) {
	key, from := newKey(t)
	_, to := newKey(t)

	tx := &pb.Tx{
		FromAddress: from,
		ToAddress:   to,
		Amount:      10,
		Timestamp:   blockchain.NowTimestamp(),
		Fee:         config.MinTxFee,
	}
	tx.Hash = blockchain.CalculateTxHash(tx)

	signature, err := crypto.Sign(hexutil.MustDecode(tx.Hash), key)
	if err != nil {
		t.Fatalf("failed to sign tx: %v", err)
	}
	tx.Signature = hexutil.Encode(signature)

	if err := blockchain.IsValidTx(tx); err == nil || !strings.Contains(err.Error(), "nonce") {
		t.Fatalf("expected zero nonce to be rejected, got: %v", err)
	}
}

func TestIsValidAddress(t *testing.T) {
	_, valid := newKey(t)

	tests := []struct {
		address string
		valid   bool
	}{
		{valid, true},
		{"0x0000000000000000000000000000000000000000", true},
		{"", false},
		{"0x123", false},
		{strings.Repeat("a", 40), false},
		{"0x" + strings.Repeat("g", 40), false},
	}

	for _, test := range tests {
		if got := blockchain.IsValidAddress(test.address); got != test.valid {
			t.Errorf("IsValidAddress(%q) = %v, want %v", test.address, got, test.valid)
		}
	}
}
