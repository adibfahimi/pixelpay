package utils_test

import (
	"crypto/ecdsa"
	"strings"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/config"
	"github.com/adibfahimi/pixelpay/utils"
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
	return newSignedTxAt(t, key, from, to, amount, utils.NowTimestamp())
}

func newSignedTxAt(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64, timestamp int64) *pb.Tx {
	t.Helper()

	tx := &pb.Tx{
		FromAddress: from,
		ToAddress:   to,
		Amount:      amount,
		Timestamp:   timestamp,
		Nonce:       utils.NewNonce(),
		Fee:         config.MinTxFee,
	}
	tx.Hash = utils.CalculateTxHash(tx)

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

	if err := utils.IsValidTx(tx); err != nil {
		t.Fatalf("expected valid tx, got: %v", err)
	}

	// Changing the amount after signing must invalidate the hash.
	tampered := proto.Clone(tx).(*pb.Tx)
	tampered.Amount = 1000
	if err := utils.IsValidTx(tampered); err == nil {
		t.Fatal("expected tampered tx to be invalid")
	}

	// Signing with a different key must not authorize the from address.
	otherKey, _ := newKey(t)
	otherTx := newSignedTx(t, otherKey, from, to, 10)
	if err := utils.VerifyTxSignature(otherTx); err == nil {
		t.Fatal("expected signature from a different key to be rejected")
	}

	// A malformed signature must be rejected.
	malformed := proto.Clone(tx).(*pb.Tx)
	malformed.Signature = "0x1234"
	if err := utils.IsValidTx(malformed); err == nil {
		t.Fatal("expected malformed signature to be rejected")
	}

	// An invalid recipient must be rejected.
	invalidTo := proto.Clone(tx).(*pb.Tx)
	invalidTo.ToAddress = "0x123"
	invalidTo.Hash = utils.CalculateTxHash(invalidTo)
	if err := utils.IsValidTx(invalidTo); err == nil {
		t.Fatal("expected invalid to address to be rejected")
	}
}

func TestIsValidCoinbaseTx(t *testing.T) {
	_, to := newKey(t)

	tx := &pb.Tx{
		ToAddress: to,
		Amount:    50,
		Timestamp: utils.NowTimestamp(),
		Nonce:     utils.NewNonce(),
	}
	tx.Hash = utils.CalculateTxHash(tx)

	if err := utils.IsValidCoinbaseTx(tx); err != nil {
		t.Fatalf("expected valid coinbase tx, got: %v", err)
	}

	if !utils.IsCoinbaseTx(tx) {
		t.Fatal("expected tx to be recognized as coinbase")
	}

	tampered := proto.Clone(tx).(*pb.Tx)
	tampered.Amount = 5000
	if err := utils.IsValidCoinbaseTx(tampered); err == nil {
		t.Fatal("expected coinbase with invalid hash to be rejected")
	}

	withSender := proto.Clone(tx).(*pb.Tx)
	withSender.FromAddress = to
	if utils.IsCoinbaseTx(withSender) {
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

	hash := utils.CalculateTxHash(base)
	if got := utils.CalculateTxHash(lowerTx); got != hash {
		t.Fatalf("lowercase hash %s does not match %s", got, hash)
	}
	if got := utils.CalculateTxHash(upperTx); got != hash {
		t.Fatalf("uppercase hash %s does not match %s", got, hash)
	}
}

func TestTransactionTimestampIsPartOfHash(t *testing.T) {
	_, from := newKey(t)
	_, to := newKey(t)

	first := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 100, Nonce: 1, Fee: 1}
	second := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 101, Nonce: 1, Fee: 1}
	third := &pb.Tx{FromAddress: from, ToAddress: to, Amount: 1, Timestamp: 100, Nonce: 2, Fee: 1}

	if utils.CalculateTxHash(first) == utils.CalculateTxHash(second) {
		t.Fatal("expected timestamps to produce different transaction hashes")
	}

	if utils.CalculateTxHash(first) == utils.CalculateTxHash(third) {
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
		Timestamp:   utils.NowTimestamp(),
		Fee:         config.MinTxFee,
	}
	tx.Hash = utils.CalculateTxHash(tx)

	signature, err := crypto.Sign(hexutil.MustDecode(tx.Hash), key)
	if err != nil {
		t.Fatalf("failed to sign tx: %v", err)
	}
	tx.Signature = hexutil.Encode(signature)

	if err := utils.IsValidTx(tx); err == nil || !strings.Contains(err.Error(), "nonce") {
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
		if got := utils.IsValidAddress(test.address); got != test.valid {
			t.Errorf("IsValidAddress(%q) = %v, want %v", test.address, got, test.valid)
		}
	}
}
