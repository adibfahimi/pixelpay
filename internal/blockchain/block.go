package blockchain

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/ethereum/go-ethereum/crypto"
)

// CalculateBlockHash returns the canonical hash of a block. String fields are
// length prefixed to avoid ambiguous concatenations.
func CalculateBlockHash(b *pb.Block) string {
	payload := fmt.Sprintf("%s|%d:%s|%d:%s|%d|%d|%d",
		config.ChainID,
		len(b.PreviousHash), b.PreviousHash,
		len(b.MerkleRoot), b.MerkleRoot,
		b.Timestamp, b.Nonce, b.Difficulty,
	)

	return crypto.Keccak256Hash([]byte(payload)).Hex()
}

// CalculateMerkleRoot computes the Merkle root of the block transactions.
func CalculateMerkleRoot(b *pb.Block) string {
	var hashes []string

	if len(b.Txs) == 0 {
		return ""
	}

	for _, tx := range b.Txs {
		hashes = append(hashes, CalculateTxHash(tx))
	}

	for len(hashes) > 1 {
		var levelHashes []string

		if len(hashes)%2 != 0 {
			hashes = append(hashes, hashes[len(hashes)-1])
		}

		for i := 0; i < len(hashes); i += 2 {
			combined := fmt.Sprintf("%s%s", hashes[i], hashes[i+1])
			hash := fmt.Sprintf("%x", crypto.Keccak256([]byte(combined)))
			levelHashes = append(levelHashes, hash)
		}

		hashes = levelHashes
	}

	return hashes[0]
}

// TargetForDifficulty returns the proof of work target for a difficulty.
func TargetForDifficulty(difficulty int64) (*big.Int, error) {
	if difficulty < 1 || difficulty > config.MaxDifficulty {
		return nil, fmt.Errorf("invalid difficulty: %d", difficulty)
	}

	return new(big.Int).Lsh(big.NewInt(1), uint(256-difficulty)), nil
}

// IsValidBlockHash checks that a block hash satisfies the block difficulty.
func IsValidBlockHash(hash string, difficulty int64) error {
	target, err := TargetForDifficulty(difficulty)
	if err != nil {
		return fmt.Errorf("invalid block: %v", err)
	}

	hashInt, ok := new(big.Int).SetString(strings.TrimPrefix(hash, "0x"), 16)
	if !ok {
		return fmt.Errorf("invalid block: hash is not valid hex")
	}

	if hashInt.Cmp(target) >= 0 {
		return fmt.Errorf("invalid block: hash does not meet difficulty target")
	}

	return nil
}

// IsValidBlock validates a block, its proof of work, its transactions and
// their signatures.
func IsValidBlock(block *pb.Block) error {
	if block.PreviousHash == "" {
		return fmt.Errorf("invalid block: previous hash is empty")
	}

	if block.Nonce <= 0 {
		return fmt.Errorf("invalid block: nonce is invalid")
	}

	if block.Timestamp <= 0 {
		return fmt.Errorf("invalid block: timestamp is invalid")
	}

	maxTimestamp := time.Now().Add(time.Duration(config.MaxBlockFutureDrift) * time.Second).Unix()
	if block.Timestamp > maxTimestamp {
		return fmt.Errorf("invalid block: timestamp is too far in the future")
	}

	if block.Hash == "" {
		return fmt.Errorf("invalid block: hash is empty")
	}

	if block.Difficulty < 1 || block.Difficulty > config.MaxDifficulty {
		return fmt.Errorf("invalid block: difficulty is invalid")
	}

	if block.MerkleRoot != CalculateMerkleRoot(block) {
		return fmt.Errorf("invalid block: merkle root is invalid")
	}

	if block.Hash != CalculateBlockHash(block) {
		return fmt.Errorf("invalid block: hash is invalid")
	}

	if err := IsValidBlockHash(block.Hash, block.Difficulty); err != nil {
		return err
	}

	coinbaseCount := 0

	for _, tx := range block.Txs {
		if IsCoinbaseTx(tx) {
			coinbaseCount++

			if coinbaseCount > 1 {
				return fmt.Errorf("invalid block: multiple coinbase transactions")
			}

			if err := IsValidCoinbaseTx(tx); err != nil {
				return fmt.Errorf("invalid block: %v", err)
			}

			continue
		}

		if err := IsValidTx(tx); err != nil {
			return fmt.Errorf("invalid block: invalid transaction: %v", err)
		}

		blockTime := time.Unix(block.Timestamp, 0)
		txTime := time.Unix(0, tx.Timestamp)

		if blockTime.Sub(txTime) > config.MaxTxAge {
			return fmt.Errorf("invalid block: transaction %s has expired", tx.Hash)
		}

		if txTime.Sub(blockTime) > config.MaxTxFutureDrift {
			return fmt.Errorf("invalid block: transaction %s is too far in the future", tx.Hash)
		}
	}

	return nil
}

// MineBlock finds a nonce that satisfies the block difficulty. It returns an
// error instead of looping forever when the nonce space is exhausted.
func MineBlock(b *pb.Block) error {
	target, err := TargetForDifficulty(b.Difficulty)
	if err != nil {
		return err
	}

	if b.Nonce < 1 {
		b.Nonce = 1
	}

	b.MerkleRoot = CalculateMerkleRoot(b)

	for {
		hash := CalculateBlockHash(b)
		hashInt, ok := new(big.Int).SetString(strings.TrimPrefix(hash, "0x"), 16)
		if ok && hashInt.Cmp(target) < 0 {
			b.Hash = hash
			return nil
		}

		if b.Nonce >= config.MaxNonce {
			return errors.New("block mining failed: nonce exhausted")
		}

		b.Nonce++
	}
}
