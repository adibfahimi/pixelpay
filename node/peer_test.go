package main

import (
	"path/filepath"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
)

func TestAdoptChainFromPeer(t *testing.T) {
	localPath := filepath.Join(t.TempDir(), "local.db")
	local, err := newServerWithDifficulty(localPath, 1)
	if err != nil {
		t.Fatalf("failed to create local server: %v", err)
	}
	t.Cleanup(func() { local.Close() })

	peer, err := newServerWithDifficulty(filepath.Join(t.TempDir(), "peer.db"), 1)
	if err != nil {
		t.Fatalf("failed to create peer server: %v", err)
	}
	t.Cleanup(func() { peer.Close() })

	_, minerAddress := testKey(t)

	bootstrap := mustGetBlockToMine(t, peer)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, peer.miningReward))
	mustAddBlock(t, peer, bootstrap)

	peer.mu.Lock()
	chain := append([]*pb.Block(nil), peer.chain...)
	difficulty := peer.difficulty
	peer.mu.Unlock()

	local.mu.Lock()
	adopted, err := local.adoptChainLocked(chain, difficulty)
	local.mu.Unlock()

	if err != nil {
		t.Fatalf("failed to adopt chain: %v", err)
	}

	if !adopted {
		t.Fatal("expected the longer peer chain to be adopted")
	}

	if len(local.chain) != 2 {
		t.Fatalf("local chain length = %d, want 2", len(local.chain))
	}

	tip := local.getLatestBlock().Hash

	if err := local.Close(); err != nil {
		t.Fatalf("failed to close local server: %v", err)
	}

	reloaded, err := newServer(localPath)
	if err != nil {
		t.Fatalf("failed to reload local server: %v", err)
	}
	t.Cleanup(func() { reloaded.Close() })

	if len(reloaded.chain) != 2 || reloaded.getLatestBlock().Hash != tip {
		t.Fatal("adopted chain was not persisted")
	}
}

func TestAdoptChainIgnoresShorterChain(t *testing.T) {
	local, err := newServerWithDifficulty("", 1)
	if err != nil {
		t.Fatalf("failed to create local server: %v", err)
	}
	defer local.Close()

	_, minerAddress := testKey(t)
	pg := mustGetBlockToMine(t, local)
	pg.Txs = append(pg.Txs, testCoinbase(t, minerAddress, local.miningReward))
	mustAddBlock(t, local, pg)

	shorter := []*pb.Block{local.chain[0]}

	local.mu.Lock()
	adopted, err := local.adoptChainLocked(shorter, local.difficulty)
	local.mu.Unlock()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if adopted {
		t.Fatal("shorter chain should not be adopted")
	}
}

func TestAdoptChainRejectsInvalidChain(t *testing.T) {
	local, err := newServerWithDifficulty("", 1)
	if err != nil {
		t.Fatalf("failed to create local server: %v", err)
	}
	defer local.Close()

	peer, err := newServerWithDifficulty("", 1)
	if err != nil {
		t.Fatalf("failed to create peer server: %v", err)
	}
	defer peer.Close()

	_, minerAddress := testKey(t)
	pg := mustGetBlockToMine(t, peer)
	pg.Txs = append(pg.Txs, testCoinbase(t, minerAddress, peer.miningReward))
	mustAddBlock(t, peer, pg)

	peer.chain[1].Txs[0].Amount = 999

	local.mu.Lock()
	adopted, err := local.adoptChainLocked(peer.chain, peer.difficulty)
	local.mu.Unlock()

	if err == nil {
		t.Fatal("expected invalid peer chain to be rejected")
	}

	if adopted {
		t.Fatal("invalid chain should not be adopted")
	}
}
