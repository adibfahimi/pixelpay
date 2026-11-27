package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	bolt "go.etcd.io/bbolt"
)

func openTestServer(t *testing.T, path string) *server {
	t.Helper()

	s, err := newServerWithDifficulty(path, 1)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	t.Cleanup(func() {
		s.Close()
	})

	return s
}

func TestPersistenceRoundTrip(t *testing.T) {
	ctx := context.Background()
	chainFile := filepath.Join(t.TempDir(), "chain.db")

	s := openTestServer(t, chainFile)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, s.miningReward))
	mustAddBlock(t, s, bootstrap)

	first := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, first); err != nil {
		t.Fatalf("failed to send first tx: %v", err)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	pending := testSignedTx(t, minerKey, minerAddress, recipient, 5)
	if _, err := s.SendTx(ctx, pending); err != nil {
		t.Fatalf("failed to send pending tx: %v", err)
	}

	chainLength := len(s.chain)
	tip := s.getLatestBlock().Hash
	minerBalance := mustBalance(t, s, minerAddress)
	recipientBalance := mustBalance(t, s, recipient)

	if err := s.Close(); err != nil {
		t.Fatalf("failed to close server: %v", err)
	}

	reloaded := openTestServer(t, chainFile)

	if len(reloaded.chain) != chainLength {
		t.Fatalf("reloaded chain length = %d, want %d", len(reloaded.chain), chainLength)
	}

	if reloaded.getLatestBlock().Hash != tip {
		t.Fatalf("reloaded tip = %s, want %s", reloaded.getLatestBlock().Hash, tip)
	}

	if len(reloaded.pendingBlock.Txs) != 1 {
		t.Fatalf("reloaded pending tx count = %d, want 1", len(reloaded.pendingBlock.Txs))
	}

	if reloaded.pendingBlock.Txs[0].Hash != pending.Hash {
		t.Fatalf("reloaded pending tx hash = %s, want %s", reloaded.pendingBlock.Txs[0].Hash, pending.Hash)
	}

	if balance := mustBalance(t, reloaded, minerAddress); balance != minerBalance {
		t.Fatalf("reloaded miner balance = %d, want %d", balance, minerBalance)
	}

	if balance := mustBalance(t, reloaded, recipient); balance != recipientBalance {
		t.Fatalf("reloaded recipient balance = %d, want %d", balance, recipientBalance)
	}
}

func TestPersistenceCreatesGenesisRecord(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "nested", "chain.db")

	s := openTestServer(t, chainFile)
	if err := s.Close(); err != nil {
		t.Fatalf("failed to close server: %v", err)
	}

	db, err := bolt.Open(chainFile, 0o600, nil)
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	defer db.Close()

	if err := db.View(func(tx *bolt.Tx) error {
		meta := tx.Bucket(metaBucket)
		if version := bytesUint64(meta.Get(versionKey)); version != stateVersion {
			t.Fatalf("state version = %d, want %d", version, stateVersion)
		}

		if tx.Bucket(blocksBucket).Get(blockKey(0)) == nil {
			t.Fatal("genesis block was not persisted")
		}

		if tx.Bucket(pendingBucket).Get(pendingKey) == nil {
			t.Fatal("pending block was not persisted")
		}

		return nil
	}); err != nil {
		t.Fatalf("failed to inspect database: %v", err)
	}
}

func TestPersistenceRejectsCorruptFile(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.db")

	if err := os.WriteFile(chainFile, []byte("this is not a bolt database"), 0o644); err != nil {
		t.Fatalf("failed to write corrupt file: %v", err)
	}

	if _, err := newServer(chainFile); err == nil {
		t.Fatal("expected corrupt chain database to be rejected")
	}
}

func TestPersistenceRejectsTamperedBlock(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.db")

	s := openTestServer(t, chainFile)
	_, minerAddress := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, s.miningReward))
	mustAddBlock(t, s, bootstrap)

	if err := s.Close(); err != nil {
		t.Fatalf("failed to close server: %v", err)
	}

	db, err := bolt.Open(chainFile, 0o600, nil)
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		blocks := tx.Bucket(blocksBucket)
		value := blocks.Get(blockKey(1))

		var block pb.Block
		if err := json.Unmarshal(value, &block); err != nil {
			return err
		}

		block.Txs[0].Amount = s.miningReward * 100

		tampered, err := json.Marshal(&block)
		if err != nil {
			return err
		}

		return blocks.Put(blockKey(1), tampered)
	}); err != nil {
		db.Close()
		t.Fatalf("failed to tamper with database: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("failed to close database: %v", err)
	}

	if _, err := newServer(chainFile); err == nil {
		t.Fatal("expected tampered block to be rejected")
	}
}

func TestPersistenceRejectsOldStateVersion(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.db")

	db, err := bolt.Open(chainFile, 0o600, nil)
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		meta, err := tx.CreateBucket(metaBucket)
		if err != nil {
			return err
		}

		return meta.Put(versionKey, uint64Bytes(3))
	}); err != nil {
		db.Close()
		t.Fatalf("failed to write old version: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("failed to close database: %v", err)
	}

	_, err = newServer(chainFile)
	if err == nil {
		t.Fatal("expected old state version to be rejected")
	}

	if !strings.Contains(err.Error(), "version") {
		t.Fatalf("expected a version error, got: %v", err)
	}
}

func TestPersistenceDisablesWithEmptyPath(t *testing.T) {
	s, err := newServer("")
	if err != nil {
		t.Fatalf("failed to create in-memory server: %v", err)
	}
	defer s.Close()

	if len(s.chain) != 1 {
		t.Fatalf("chain length = %d, want 1", len(s.chain))
	}

	if s.pendingBlock == nil {
		t.Fatal("pending block was not initialized")
	}
}
