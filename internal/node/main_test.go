package node

import (
	"context"
	"crypto/ecdsa"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func newTestServer(t *testing.T) *server {
	t.Helper()

	s, err := newServerWithDifficulty(filepath.Join(t.TempDir(), "chain.db"), 1)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	t.Cleanup(func() {
		s.Close()
	})

	return s
}

func testKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	return key, crypto.PubkeyToAddress(key.PublicKey).Hex()
}

func testSignedTx(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64) *pb.Tx {
	return testSignedTxAt(t, key, from, to, amount, blockchain.NowTimestamp())
}

func testSignedTxFee(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64, fee int64) *pb.Tx {
	t.Helper()

	tx := testSignedTxAt(t, key, from, to, amount, blockchain.NowTimestamp())
	tx.Fee = fee
	tx.Hash = blockchain.CalculateTxHash(tx)

	signature, err := crypto.Sign(hexutil.MustDecode(tx.Hash), key)
	if err != nil {
		t.Fatalf("failed to sign tx: %v", err)
	}
	tx.Signature = hexutil.Encode(signature)

	return tx
}

func testSignedTxAt(t *testing.T, key *ecdsa.PrivateKey, from string, to string, amount int64, timestamp int64) *pb.Tx {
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

func testCoinbase(t *testing.T, to string, amount int64) *pb.Tx {
	t.Helper()

	tx := &pb.Tx{
		ToAddress: to,
		Amount:    amount,
		Timestamp: blockchain.NowTimestamp(),
		Nonce:     blockchain.NewNonce(),
	}
	tx.Hash = blockchain.CalculateTxHash(tx)

	return tx
}

func coinbaseAmount(t *testing.T, s *server, txs []*pb.Tx) int64 {
	t.Helper()

	amount := config.BlockReward(int64(len(s.chain)), s.miningReward)

	for _, tx := range txs {
		if !blockchain.IsCoinbaseTx(tx) {
			amount += tx.Fee
		}
	}

	return amount
}

func mustGetBlockToMine(t *testing.T, s *server) *pb.Block {
	t.Helper()

	res, err := s.GetBlockToMine(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("failed to get block to mine: %v", err)
	}

	return res.Block
}

func mustAddBlock(t *testing.T, s *server, block *pb.Block) {
	t.Helper()

	if err := blockchain.MineBlock(block); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	if _, err := s.AddBlock(context.Background(), block); err != nil {
		t.Fatalf("failed to add block: %v", err)
	}
}

func mustBalance(t *testing.T, s *server, address string) int64 {
	t.Helper()

	res, err := s.GetBalance(context.Background(), &pb.AddressRequest{Address: address})
	if err != nil {
		t.Fatalf("failed to get balance: %v", err)
	}

	return res.Balance
}

func requireCode(t *testing.T, err error, code codes.Code) {
	t.Helper()

	if status.Code(err) != code {
		t.Fatalf("expected error code %v, got %v (%v)", code, status.Code(err), err)
	}
}

func TestNodeBootstrapAndTransfer(t *testing.T) {
	ctx := context.Background()

	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	// The first block may contain only the coinbase so that a miner can
	// bootstrap its balance.
	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	if balance := mustBalance(t, s, minerAddress); balance != s.miningReward {
		t.Fatalf("expected bootstrap balance %d, got %d", s.miningReward, balance)
	}

	tx := testSignedTx(t, minerKey, minerAddress, recipient, 10)

	if _, err := s.SendTx(ctx, tx); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	// The same transaction cannot be replayed into the pool.
	_, err := s.SendTx(ctx, tx)
	requireCode(t, err, codes.AlreadyExists)

	// A sender cannot spend more than its balance.
	overspend := testSignedTx(t, minerKey, minerAddress, recipient, s.miningReward+1)
	_, err = s.SendTx(ctx, overspend)
	requireCode(t, err, codes.FailedPrecondition)

	// A transaction signed by somebody else must not be accepted.
	otherKey, _ := testKey(t)
	forged := testSignedTx(t, otherKey, minerAddress, recipient, 5)
	_, err = s.SendTx(ctx, forged)
	requireCode(t, err, codes.InvalidArgument)

	// The block must contain the pending transaction plus the reward.
	block := mustGetBlockToMine(t, s)
	if len(block.Txs) != 1 {
		t.Fatalf("expected 1 pending tx, got %d", len(block.Txs))
	}

	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	if balance := mustBalance(t, s, minerAddress); balance != s.miningReward-10+s.miningReward {
		t.Fatalf("unexpected miner balance: %d", balance)
	}

	if balance := mustBalance(t, s, recipient); balance != 10 {
		t.Fatalf("unexpected recipient balance: %d", balance)
	}

	txRes, err := s.GetTxByHash(ctx, &pb.HashRequest{Hash: tx.Hash})
	if err != nil {
		t.Fatalf("failed to find tx: %v", err)
	}
	if txRes.Hash != tx.Hash {
		t.Fatalf("unexpected tx hash: %s", txRes.Hash)
	}
}

func TestAddBlockReportsStaleTip(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	tx := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, tx); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	// Re-submit the block after another block has advanced the tip.
	_, err := s.AddBlock(ctx, block)
	requireCode(t, err, codes.Aborted)

	if !strings.Contains(err.Error(), "previous hash") {
		t.Fatalf("expected a previous hash error, got: %v", err)
	}
}

func TestAddBlockRejectsUnknownTransaction(t *testing.T) {
	ctx := context.Background()

	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	// Keep a valid transaction in the pool so that mining is allowed.
	pending := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, pending); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	// A miner must not be able to include a transaction that was never
	// submitted to the node.
	unknown := testSignedTx(t, minerKey, minerAddress, recipient, 5)
	block := mustGetBlockToMine(t, s)
	block.Txs = []*pb.Tx{unknown, testCoinbase(t, minerAddress, coinbaseAmount(t, s, []*pb.Tx{unknown}))}

	if err := blockchain.MineBlock(block); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	_, err := s.AddBlock(ctx, block)
	requireCode(t, err, codes.InvalidArgument)
}

func TestAddBlockRejectsWrongDifficultyAndReward(t *testing.T) {
	ctx := context.Background()

	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	pending := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, pending); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	wrongReward := mustGetBlockToMine(t, s)
	wrongReward.Txs = append(wrongReward.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, wrongReward.Txs)+1))
	if err := blockchain.MineBlock(wrongReward); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	_, err := s.AddBlock(ctx, wrongReward)
	requireCode(t, err, codes.InvalidArgument)

	wrongDifficulty := mustGetBlockToMine(t, s)
	wrongDifficulty.Difficulty = 2
	wrongDifficulty.Txs = append(wrongDifficulty.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, wrongDifficulty.Txs)))
	if err := blockchain.MineBlock(wrongDifficulty); err != nil {
		t.Fatalf("failed to mine block: %v", err)
	}

	_, err = s.AddBlock(ctx, wrongDifficulty)
	requireCode(t, err, codes.InvalidArgument)
}

func TestAddressCaseIsCaseInsensitive(t *testing.T) {
	ctx := context.Background()

	s := newTestServer(t)

	aKey, aAddress := testKey(t)
	bKey, bAddress := testKey(t)

	aUpper := "0x" + strings.ToUpper(aAddress[2:])
	bLower := "0x" + strings.ToLower(bAddress[2:])
	bUpper := "0x" + strings.ToUpper(bAddress[2:])

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, aAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	send := testSignedTx(t, aKey, aAddress, bLower, 10)
	if _, err := s.SendTx(ctx, send); err != nil {
		t.Fatalf("failed to send tx to lowercase address: %v", err)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, aAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	for _, address := range []string{bAddress, bLower, bUpper} {
		if balance := mustBalance(t, s, address); balance != 10 {
			t.Fatalf("balance for %s = %d, want 10", address, balance)
		}
	}

	spend := testSignedTx(t, bKey, bLower, aUpper, 4)
	if _, err := s.SendTx(ctx, spend); err != nil {
		t.Fatalf("failed to spend from lowercase address: %v", err)
	}

	block = mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, aAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	for _, address := range []string{bAddress, bLower, bUpper} {
		if balance := mustBalance(t, s, address); balance != 5 {
			t.Fatalf("balance for %s = %d, want 5", address, balance)
		}
	}

	for _, address := range []string{aAddress, aUpper, strings.ToLower(aAddress)} {
		if balance := mustBalance(t, s, address); balance != 145 {
			t.Fatalf("balance for %s = %d, want 145", address, balance)
		}
	}
}

func TestIdenticalTransfersWithNanosecondTimestamps(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	timestamp := blockchain.NowTimestamp()
	first := testSignedTxAt(t, minerKey, minerAddress, recipient, 7, timestamp)
	second := testSignedTxAt(t, minerKey, minerAddress, recipient, 7, timestamp+1)

	if first.Hash == second.Hash {
		t.Fatal("expected identical transfers with different timestamps to have different hashes")
	}

	if _, err := s.SendTx(ctx, first); err != nil {
		t.Fatalf("failed to send first tx: %v", err)
	}

	if _, err := s.SendTx(ctx, second); err != nil {
		t.Fatalf("failed to send second identical tx: %v", err)
	}

	block := mustGetBlockToMine(t, s)
	if len(block.Txs) != 2 {
		t.Fatalf("pending tx count = %d, want 2", len(block.Txs))
	}

	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	if balance := mustBalance(t, s, recipient); balance != 14 {
		t.Fatalf("recipient balance = %d, want 14", balance)
	}
}

func TestEmptyBlocksAreRateLimited(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	_, minerAddress := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	s.minBlockInterval = 3600

	if _, err := s.GetBlockToMine(ctx, &pb.Empty{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected empty block to be rate limited, got: %v", err)
	}

	empty := &pb.Block{
		PreviousHash: s.getLatestBlock().Hash,
		Txs:          []*pb.Tx{testCoinbase(t, minerAddress, s.miningReward)},
		Timestamp:    time.Now().Unix(),
		Difficulty:   s.difficulty,
	}
	if err := blockchain.MineBlock(empty); err != nil {
		t.Fatalf("failed to mine empty block: %v", err)
	}

	if _, err := s.AddBlock(ctx, empty); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected empty block to be rejected, got: %v", err)
	}

	s.minBlockInterval = 0

	if _, err := s.GetBlockToMine(ctx, &pb.Empty{}); err != nil {
		t.Fatalf("expected empty block to be available, got: %v", err)
	}

	if _, err := s.AddBlock(ctx, empty); err != nil {
		t.Fatalf("expected empty block to be accepted, got: %v", err)
	}

	if len(s.chain) != 3 {
		t.Fatalf("chain length = %d, want 3", len(s.chain))
	}
}

func TestBlocksWithTransactionsAreNotDelayed(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	s.minBlockInterval = 3600

	tx := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, tx); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	if balance := mustBalance(t, s, recipient); balance != 10 {
		t.Fatalf("recipient balance = %d, want 10", balance)
	}
}

func TestSendTxRejectsExpiredAndFutureTransactions(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	key, from := testKey(t)
	_, to := testKey(t)

	expired := testSignedTxAt(t, key, from, to, 10,
		blockchain.NowTimestamp()-int64(config.MaxTxAge)-int64(time.Second))

	_, err := s.SendTx(ctx, expired)
	requireCode(t, err, codes.InvalidArgument)
	if !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected an expiry error, got: %v", err)
	}

	future := testSignedTxAt(t, key, from, to, 10,
		blockchain.NowTimestamp()+int64(config.MaxTxFutureDrift)+int64(time.Second))

	_, err = s.SendTx(ctx, future)
	requireCode(t, err, codes.InvalidArgument)
	if !strings.Contains(err.Error(), "future") {
		t.Fatalf("expected a future timestamp error, got: %v", err)
	}
}

func TestGetBlockToMinePrunesExpiredTransactions(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	_, minerAddress := testKey(t)
	key, from := testKey(t)
	_, to := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	expired := testSignedTxAt(t, key, from, to, 10,
		blockchain.NowTimestamp()-int64(config.MaxTxAge)-int64(time.Second))

	s.mu.Lock()
	s.pendingBlock.Txs = []*pb.Tx{expired}
	s.minBlockInterval = 0
	s.mu.Unlock()

	res, err := s.GetBlockToMine(ctx, &pb.Empty{})
	if err != nil {
		t.Fatalf("failed to get block to mine: %v", err)
	}

	if len(res.Block.Txs) != 0 {
		t.Fatalf("expected expired transaction to be pruned, got %d txs", len(res.Block.Txs))
	}

	s.mu.Lock()
	pending := len(s.pendingBlock.Txs)
	s.mu.Unlock()

	if pending != 0 {
		t.Fatalf("expected pending pool to be empty, got %d txs", pending)
	}
}

func TestSendTxLimitsPendingPerAccount(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)
	s.maxPendingPerAccount = 2

	key, minerAddress := testKey(t)
	_, to := testKey(t)
	from := minerAddress

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	for i := 0; i < 2; i++ {
		tx := testSignedTx(t, key, from, to, 1)
		if _, err := s.SendTx(ctx, tx); err != nil {
			t.Fatalf("failed to send tx %d: %v", i, err)
		}
	}

	tx := testSignedTx(t, key, from, to, 1)
	_, err := s.SendTx(ctx, tx)
	requireCode(t, err, codes.ResourceExhausted)
}

func TestMempoolPrioritizesAndEvictsByFee(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)
	s.maxPendingTxs = 2
	s.maxPendingPerAccount = 10

	key, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	low := testSignedTxFee(t, key, minerAddress, recipient, 1, 1)
	medium := testSignedTxFee(t, key, minerAddress, recipient, 1, 2)

	if _, err := s.SendTx(ctx, low); err != nil {
		t.Fatalf("failed to send low-fee tx: %v", err)
	}
	if _, err := s.SendTx(ctx, medium); err != nil {
		t.Fatalf("failed to send medium-fee tx: %v", err)
	}

	res, err := s.GetBlockToMine(ctx, &pb.Empty{})
	if err != nil {
		t.Fatalf("failed to get block to mine: %v", err)
	}

	block := res.Block
	if len(block.Txs) != 2 || block.Txs[0].Fee != 2 || block.Txs[1].Fee != 1 {
		t.Fatalf("pending txs were not ordered by fee: %+v", block.Txs)
	}

	if res.Reward != config.BlockReward(int64(len(s.chain)), s.miningReward)+3 {
		t.Fatalf("reward = %d, want base + fees", res.Reward)
	}

	replacementLow := testSignedTxFee(t, key, minerAddress, recipient, 1, 1)
	if _, err := s.SendTx(ctx, replacementLow); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected low-fee transaction to be rejected, got: %v", err)
	}

	high := testSignedTxFee(t, key, minerAddress, recipient, 1, 5)
	if _, err := s.SendTx(ctx, high); err != nil {
		t.Fatalf("failed to send high-fee tx: %v", err)
	}

	block = mustGetBlockToMine(t, s)
	if len(block.Txs) != 2 || block.Txs[0].Fee != 5 || block.Txs[1].Fee != 2 {
		t.Fatalf("mempool did not evict the lowest fee: %+v", block.Txs)
	}
}

func TestSendTxRejectsFeeBelowMinimum(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	key, minerAddress := testKey(t)
	_, recipient := testKey(t)

	tx := testSignedTxFee(t, key, minerAddress, recipient, 1, 0)

	if _, err := s.SendTx(ctx, tx); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected low fee to be rejected, got: %v", err)
	}
}

func TestGetAccountIncludesPending(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	tx := testSignedTx(t, minerKey, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, tx); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	account, err := s.GetAccount(ctx, &pb.AddressRequest{Address: minerAddress})
	if err != nil {
		t.Fatalf("failed to get account: %v", err)
	}

	if account.Balance != 50 || account.Pending != 11 || account.Available != 39 {
		t.Fatalf("account = %+v, want balance 50 pending 11 available 39", account)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	account, err = s.GetAccount(ctx, &pb.AddressRequest{Address: minerAddress})
	if err != nil {
		t.Fatalf("failed to get account: %v", err)
	}

	if account.Balance != 90 || account.Pending != 0 || account.Available != 90 {
		t.Fatalf("account = %+v, want balance 90 pending 0 available 90", account)
	}
}

func TestSubmitBlockAcceptsPeerBlock(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	key, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	tx := testSignedTx(t, key, minerAddress, recipient, 10)

	block := &pb.Block{
		PreviousHash: s.getLatestBlock().Hash,
		Txs:          []*pb.Tx{tx},
		Timestamp:    time.Now().Unix(),
		Difficulty:   s.difficulty,
	}
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))

	if err := blockchain.MineBlock(block); err != nil {
		t.Fatalf("failed to mine peer block: %v", err)
	}

	res, err := s.SubmitBlock(ctx, block)
	if err != nil {
		t.Fatalf("failed to submit peer block: %v", err)
	}

	if !res.Accepted {
		t.Fatal("expected peer block to be accepted")
	}

	if len(s.chain) != 3 {
		t.Fatalf("chain length = %d, want 3", len(s.chain))
	}

	if balance := mustBalance(t, s, minerAddress); balance != 90 {
		t.Fatalf("miner balance = %d, want 90", balance)
	}

	if balance := mustBalance(t, s, recipient); balance != 10 {
		t.Fatalf("recipient balance = %d, want 10", balance)
	}

	replay, err := s.SubmitBlock(ctx, block)
	if err != nil {
		t.Fatalf("failed to replay peer block: %v", err)
	}

	if replay.Accepted {
		t.Fatal("expected duplicate peer block to be ignored")
	}
}

func TestListAccountTransactions(t *testing.T) {
	ctx := context.Background()
	s := newTestServer(t)

	key, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	history, err := s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: minerAddress})
	if err != nil {
		t.Fatalf("failed to get history: %v", err)
	}

	if history.Total != 1 || len(history.Transactions) != 1 {
		t.Fatalf("expected one mined transaction, got total=%d len=%d", history.Total, len(history.Transactions))
	}

	if history.Transactions[0].Direction != "mined" || history.Transactions[0].Amount != 50 {
		t.Fatalf("unexpected mined entry: %+v", history.Transactions[0])
	}

	tx := testSignedTx(t, key, minerAddress, recipient, 10)
	if _, err := s.SendTx(ctx, tx); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	history, err = s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: minerAddress})
	if err != nil {
		t.Fatalf("failed to get pending history: %v", err)
	}

	if history.Total != 2 || !history.Transactions[0].Pending || history.Transactions[0].Direction != "sent" {
		t.Fatalf("unexpected pending sent history: %+v", history.Transactions)
	}

	recipientHistory, err := s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: recipient})
	if err != nil {
		t.Fatalf("failed to get recipient history: %v", err)
	}

	if recipientHistory.Total != 1 || !recipientHistory.Transactions[0].Pending || recipientHistory.Transactions[0].Direction != "received" {
		t.Fatalf("unexpected pending received history: %+v", recipientHistory.Transactions)
	}

	block := mustGetBlockToMine(t, s)
	block.Txs = append(block.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, block.Txs)))
	mustAddBlock(t, s, block)

	history, err = s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: minerAddress, Limit: 1, Offset: 1})
	if err != nil {
		t.Fatalf("failed to get paginated history: %v", err)
	}

	if history.Total != 3 || len(history.Transactions) != 1 || history.Transactions[0].Pending {
		t.Fatalf("unexpected paginated history: %+v", history)
	}

	recipientHistory, err = s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: recipient})
	if err != nil {
		t.Fatalf("failed to get confirmed recipient history: %v", err)
	}

	if recipientHistory.Total != 1 || recipientHistory.Transactions[0].Pending || recipientHistory.Transactions[0].BlockHeight != 2 {
		t.Fatalf("unexpected confirmed recipient history: %+v", recipientHistory.Transactions)
	}

	if _, err := s.ListAccountTransactions(ctx, &pb.AccountTxRequest{Address: "0x123"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected invalid address error, got: %v", err)
	}
}

func TestGetBlockToMineReturnsCopy(t *testing.T) {
	ctx := context.Background()

	s := newTestServer(t)

	minerKey, minerAddress := testKey(t)
	_, recipient := testKey(t)

	bootstrap := mustGetBlockToMine(t, s)
	bootstrap.Txs = append(bootstrap.Txs, testCoinbase(t, minerAddress, coinbaseAmount(t, s, bootstrap.Txs)))
	mustAddBlock(t, s, bootstrap)

	if _, err := s.SendTx(ctx, testSignedTx(t, minerKey, minerAddress, recipient, 10)); err != nil {
		t.Fatalf("failed to send tx: %v", err)
	}

	first := mustGetBlockToMine(t, s)
	if len(first.Txs) != 1 {
		t.Fatalf("expected 1 pending tx, got %d", len(first.Txs))
	}

	// Mutating the response must not mutate the node's pending block.
	first.Txs = nil

	second := mustGetBlockToMine(t, s)
	if len(second.Txs) != 1 {
		t.Fatalf("node pending block was modified through the response: got %d txs", len(second.Txs))
	}
}
