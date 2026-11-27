package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersistenceRoundTrip(t *testing.T) {
	ctx := context.Background()
	chainFile := filepath.Join(t.TempDir(), "chain.json")

	s, err := newServerWithDifficulty(chainFile, 1)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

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
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, s.miningReward))
	mustAddBlock(t, s, block)

	pending := testSignedTx(t, minerKey, minerAddress, recipient, 5)
	if _, err := s.SendTx(ctx, pending); err != nil {
		t.Fatalf("failed to send pending tx: %v", err)
	}

	chainLength := len(s.chain)
	tip := s.getLatestBlock().Hash
	minerBalance := mustBalance(t, s, minerAddress)
	recipientBalance := mustBalance(t, s, recipient)

	reloaded, err := newServer(chainFile)
	if err != nil {
		t.Fatalf("failed to reload server: %v", err)
	}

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

func TestPersistenceCreatesGenesisFile(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "nested", "chain.json")

	if _, err := newServer(chainFile); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	data, err := os.ReadFile(chainFile)
	if err != nil {
		t.Fatalf("failed to read chain file: %v", err)
	}

	var state persistentState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("failed to decode chain file: %v", err)
	}

	if len(state.Chain) != 1 {
		t.Fatalf("genesis chain length = %d, want 1", len(state.Chain))
	}

	if state.Pending == nil {
		t.Fatal("pending block was not persisted")
	}

	if state.Version != stateVersion {
		t.Fatalf("state version = %d, want %d", state.Version, stateVersion)
	}
}

func TestPersistenceRejectsOldStateVersion(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.json")

	if err := os.WriteFile(chainFile, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("failed to write old state file: %v", err)
	}

	_, err := newServer(chainFile)
	if err == nil {
		t.Fatal("expected old state version to be rejected")
	}

	if !strings.Contains(err.Error(), "version") {
		t.Fatalf("expected a version error, got: %v", err)
	}
}

func TestPersistenceRejectsCorruptFile(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.json")

	if err := os.WriteFile(chainFile, []byte("this is not json"), 0o644); err != nil {
		t.Fatalf("failed to write corrupt file: %v", err)
	}

	if _, err := newServer(chainFile); err == nil {
		t.Fatal("expected corrupt chain file to be rejected")
	}
}

func TestPersistenceRejectsTamperedBlock(t *testing.T) {
	chainFile := filepath.Join(t.TempDir(), "chain.json")

	s, err := newServerWithDifficulty(chainFile, 1)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	_, minerAddress := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, s.miningReward))
	mustAddBlock(t, s, bootstrap)

	data, err := os.ReadFile(chainFile)
	if err != nil {
		t.Fatalf("failed to read chain file: %v", err)
	}

	var state persistentState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("failed to decode chain file: %v", err)
	}

	state.Chain[1].Txs[0].Amount = s.miningReward * 100

	tampered, err := json.Marshal(&state)
	if err != nil {
		t.Fatalf("failed to encode tampered state: %v", err)
	}

	if err := os.WriteFile(chainFile, tampered, 0o644); err != nil {
		t.Fatalf("failed to write tampered file: %v", err)
	}

	if _, err := newServer(chainFile); err == nil {
		t.Fatal("expected tampered block to be rejected")
	}
}

func TestPersistenceDisablesWithEmptyPath(t *testing.T) {
	s, err := newServer("")
	if err != nil {
		t.Fatalf("failed to create in-memory server: %v", err)
	}

	if len(s.chain) != 1 {
		t.Fatalf("chain length = %d, want 1", len(s.chain))
	}

	if s.pendingBlock == nil {
		t.Fatal("pending block was not initialized")
	}
}
