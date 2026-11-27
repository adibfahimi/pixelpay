package node

import (
	"path/filepath"
	"testing"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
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

func TestAdoptChainTieBreak(t *testing.T) {
	local, err := newServerWithDifficulty("", 1)
	if err != nil {
		t.Fatalf("failed to create local server: %v", err)
	}
	defer local.Close()

	_, minerAddress := testKey(t)
	genesis := local.chain[0]

	makeFork := func(timestamp int64) *pb.Block {
		block := &pb.Block{
			PreviousHash: genesis.Hash,
			Txs:          []*pb.Tx{testCoinbase(t, minerAddress, local.miningReward)},
			Timestamp:    timestamp,
			Difficulty:   1,
		}

		if err := blockchain.MineBlock(block); err != nil {
			t.Fatalf("failed to mine fork: %v", err)
		}

		return block
	}

	first := makeFork(time.Now().Unix())
	second := makeFork(time.Now().Unix() + 1)

	if first.Hash == second.Hash {
		t.Fatal("expected different fork hashes")
	}

	small, large := first, second
	if small.Hash > large.Hash {
		small, large = large, small
	}

	smallChain := []*pb.Block{genesis, small}
	largeChain := []*pb.Block{genesis, large}

	local.chain = largeChain
	local.pendingBlock = newPendingBlock(large.Hash, 1)

	adopted, err := local.adoptChainLocked(smallChain, 1)
	if err != nil {
		t.Fatalf("failed to adopt smaller tip: %v", err)
	}

	if !adopted || local.getLatestBlock().Hash != small.Hash {
		t.Fatal("equal-height chain with the smaller tip hash should win")
	}

	local.chain = smallChain
	local.pendingBlock = newPendingBlock(small.Hash, 1)

	adopted, err = local.adoptChainLocked(largeChain, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if adopted {
		t.Fatal("equal-height chain with the larger tip hash should not win")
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
