package blockchain_test

import (
	"math/big"
	"strings"
	"testing"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"google.golang.org/protobuf/proto"
)

func testBlock(t *testing.T, difficulty int64) *pb.Block {
	t.Helper()

	minerKey, minerAddress := newKey(t)
	_, recipient := newKey(t)

	tx := newSignedTx(t, minerKey, minerAddress, recipient, 10)

	coinbase := &pb.Tx{
		ToAddress: minerAddress,
		Amount:    50,
		Timestamp: blockchain.NowTimestamp(),
		Nonce:     blockchain.NewNonce(),
	}
	coinbase.Hash = blockchain.CalculateTxHash(coinbase)

	block := &pb.Block{
		PreviousHash: "0x" + strings.Repeat("1", 64),
		Txs:          []*pb.Tx{tx, coinbase},
		Timestamp:    time.Now().Unix(),
		Difficulty:   difficulty,
	}

	if err := blockchain.MineBlock(block); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	return block
}

func TestMineAndValidateBlock(t *testing.T) {
	block := testBlock(t, 1)

	if err := blockchain.IsValidBlock(block); err != nil {
		t.Fatalf("expected valid block, got: %v", err)
	}

	// A different merkle root must invalidate the block.
	tamperedMerkle := proto.Clone(block).(*pb.Block)
	tamperedMerkle.MerkleRoot = "deadbeef"
	if err := blockchain.IsValidBlock(tamperedMerkle); err == nil {
		t.Fatal("expected invalid merkle root to be rejected")
	}

	// Changing the declared difficulty must invalidate the block hash.
	tooHard := proto.Clone(block).(*pb.Block)
	tooHard.Difficulty = 32
	if err := blockchain.IsValidBlock(tooHard); err == nil {
		t.Fatal("expected block with modified difficulty to be rejected")
	}

	// Multiple coinbase transactions are not allowed.
	multiCoinbase := proto.Clone(block).(*pb.Block)
	multiCoinbase.Txs = append(append([]*pb.Tx{}, block.Txs...), block.Txs[len(block.Txs)-1])
	if err := blockchain.MineBlock(multiCoinbase); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}
	if err := blockchain.IsValidBlock(multiCoinbase); err == nil {
		t.Fatal("expected multiple coinbase transactions to be rejected")
	}

	// The transaction hash does not cover the signature, so replacing the
	// signature with one from another key leaves the block hash valid but must
	// still fail signature verification.
	otherKey, _ := newKey(t)
	badSignatureTx := proto.Clone(block.Txs[0]).(*pb.Tx)
	signature, err := crypto.Sign(hexutil.MustDecode(badSignatureTx.Hash), otherKey)
	if err != nil {
		t.Fatalf("failed to sign tx: %v", err)
	}
	badSignatureTx.Signature = hexutil.Encode(signature)

	badSignatureBlock := proto.Clone(block).(*pb.Block)
	badSignatureBlock.Txs = []*pb.Tx{badSignatureTx, block.Txs[1]}
	if err := blockchain.IsValidBlock(badSignatureBlock); err == nil {
		t.Fatal("expected block with invalid signature to be rejected")
	}
}

func TestTargetForDifficulty(t *testing.T) {
	if _, err := blockchain.TargetForDifficulty(0); err == nil {
		t.Fatal("expected difficulty 0 to be rejected")
	}

	if _, err := blockchain.TargetForDifficulty(65); err == nil {
		t.Fatal("expected difficulty above the maximum to be rejected")
	}

	target, err := blockchain.TargetForDifficulty(1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := new(big.Int).Lsh(big.NewInt(1), 255)
	if target.Cmp(expected) != 0 {
		t.Fatalf("expected difficulty 1 target to be 2^255, got %s", target)
	}
}

func TestIsValidBlockRejectsExpiredTransaction(t *testing.T) {
	minerKey, minerAddress := newKey(t)
	_, recipient := newKey(t)

	expired := newSignedTxAt(t, minerKey, minerAddress, recipient, 10,
		blockchain.NowTimestamp()-int64(config.MaxTxAge)-int64(time.Second))

	coinbase := &pb.Tx{
		ToAddress: minerAddress,
		Amount:    50,
		Timestamp: blockchain.NowTimestamp(),
		Nonce:     blockchain.NewNonce(),
	}
	coinbase.Hash = blockchain.CalculateTxHash(coinbase)

	block := &pb.Block{
		PreviousHash: "0x" + strings.Repeat("1", 64),
		Txs:          []*pb.Tx{expired, coinbase},
		Timestamp:    time.Now().Unix(),
		Difficulty:   1,
	}

	if err := blockchain.MineBlock(block); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	if err := blockchain.IsValidBlock(block); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected expired transaction to be rejected, got: %v", err)
	}
}

func TestIsValidBlockHash(t *testing.T) {
	block := testBlock(t, 1)

	if err := blockchain.IsValidBlockHash(block.Hash, 1); err != nil {
		t.Fatalf("expected mined hash to be valid: %v", err)
	}

	tooHard := "0x" + strings.Repeat("f", 64)
	if err := blockchain.IsValidBlockHash(tooHard, 1); err == nil {
		t.Fatal("expected hash above the target to be rejected")
	}
}
