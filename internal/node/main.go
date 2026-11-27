package node

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	bolt "go.etcd.io/bbolt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type server struct {
	pb.UnimplementedBlockchainServiceServer

	mu                   sync.Mutex
	difficulty           int64
	chain                []*pb.Block
	pendingBlock         *pb.Block
	miningReward         int64
	minBlockInterval     int64
	maxPendingPerAccount int
	maxPendingTxs        int
	chainFile            string
	db                   *bolt.DB
	peers                []string
}

func newPendingBlock(previousHash string, difficulty int64) *pb.Block {
	return &pb.Block{
		Hash:         "",
		PreviousHash: previousHash,
		MerkleRoot:   "",
		Txs:          []*pb.Tx{},
		Timestamp:    time.Now().Unix(),
		Nonce:        0,
		Difficulty:   difficulty,
	}
}

// getLatestBlock must be called while holding s.mu.
func (s *server) getLatestBlock() *pb.Block {
	return s.chain[len(s.chain)-1]
}

// balanceLocked must be called while holding s.mu.
func (s *server) balanceLocked(address string) int64 {
	balance := int64(0)

	for _, block := range s.chain {
		for _, tx := range block.Txs {
			if blockchain.AddressesEqual(tx.FromAddress, address) {
				balance -= tx.Amount + tx.Fee
			}

			if blockchain.AddressesEqual(tx.ToAddress, address) {
				balance += tx.Amount
			}
		}
	}

	return balance
}

// validateBlockTxsLocked makes sure the block pays the expected reward and
// never spends more than the sender owns. When requirePending is true every
// non-coinbase transaction must already be in the local pool; peer blocks set
// it to false because their transactions may not have reached us yet. It must
// be called while holding s.mu.
func (s *server) validateBlockTxsLocked(block *pb.Block, requirePending bool) error {
	pending := make(map[string]bool, len(s.pendingBlock.Txs))
	for _, tx := range s.pendingBlock.Txs {
		pending[tx.Hash] = true
	}

	known := make(map[string]bool)

	for _, chainBlock := range s.chain {
		for _, tx := range chainBlock.Txs {
			known[tx.Hash] = true
		}
	}

	balances := make(map[string]int64)
	balanceOf := func(address string) int64 {
		if balance, ok := balances[address]; ok {
			return balance
		}

		balance := s.balanceLocked(address)
		balances[address] = balance

		return balance
	}

	coinbaseCount := 0
	totalFees := int64(0)

	for _, tx := range block.Txs {
		if !blockchain.IsCoinbaseTx(tx) {
			totalFees += tx.Fee
		}
	}

	expectedReward := config.BlockReward(int64(len(s.chain)), s.miningReward) + totalFees

	for _, tx := range block.Txs {
		to := blockchain.NormalizeAddress(tx.ToAddress)

		if blockchain.IsCoinbaseTx(tx) {
			coinbaseCount++

			if coinbaseCount > 1 {
				return fmt.Errorf("multiple coinbase transactions")
			}

			if tx.Amount != expectedReward {
				return fmt.Errorf("invalid coinbase amount: got %d, want %d", tx.Amount, expectedReward)
			}

			balances[to] = balanceOf(to) + tx.Amount
			continue
		}

		if known[tx.Hash] {
			return fmt.Errorf("block contains transaction already in the chain: %s", tx.Hash)
		}

		if requirePending && !pending[tx.Hash] {
			return fmt.Errorf("block contains unknown transaction %s", tx.Hash)
		}

		delete(pending, tx.Hash)

		from := blockchain.NormalizeAddress(tx.FromAddress)

		if balanceOf(from) < tx.Amount+tx.Fee {
			return fmt.Errorf("insufficient balance for %s", tx.FromAddress)
		}

		balances[from] = balanceOf(from) - tx.Amount - tx.Fee
		balances[to] = balanceOf(to) + tx.Amount
	}

	return nil
}

// blockIntervalElapsedLocked reports whether enough time has passed since the
// last block to mine another empty block. It must be called while holding
// s.mu.
func (s *server) blockIntervalElapsedLocked() bool {
	if len(s.chain) == 1 {
		return true
	}

	return time.Now().Unix() >= s.getLatestBlock().Timestamp+s.minBlockInterval
}

// canMineLocked reports whether a block can be produced. Empty blocks are
// rate limited so the chain cannot grow without bound, while blocks that
// contain user transactions are produced immediately. It must be called while
// holding s.mu.
func (s *server) canMineLocked() bool {
	if len(s.pendingBlock.Txs) > 0 {
		return true
	}

	return s.blockIntervalElapsedLocked()
}

func (s *server) GetAllBlocks(req *pb.Empty, stream pb.BlockchainService_GetAllBlocksServer) error {
	s.mu.Lock()
	blocks := make([]*pb.Block, len(s.chain))
	copy(blocks, s.chain)
	s.mu.Unlock()

	for _, block := range blocks {
		if err := stream.Send(block); err != nil {
			return err
		}
	}

	return nil
}

func (s *server) GetBlockByHash(ctx context.Context, req *pb.HashRequest) (*pb.BlockResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, block := range s.chain {
		if block.Hash == req.Hash {
			return &pb.BlockResponse{
				Block: block,
			}, nil
		}
	}

	return nil, status.Error(codes.NotFound, "block not found")
}

func (s *server) AddBlock(ctx context.Context, req *pb.Block) (*pb.BlockResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "block is required")
	}

	// Stateless validation (hash, proof of work and signatures) can be done
	// without holding the node lock.
	if err := blockchain.IsValidBlock(req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	latestBlock := s.getLatestBlock()

	if latestBlock.Hash != req.PreviousHash {
		return nil, status.Error(codes.Aborted, "invalid previous hash: chain tip changed")
	}

	if req.Difficulty != s.difficulty {
		return nil, status.Error(codes.InvalidArgument, "invalid difficulty")
	}

	if req.Timestamp < latestBlock.Timestamp {
		return nil, status.Error(codes.InvalidArgument, "invalid timestamp")
	}

	hasTransactions := false
	for _, tx := range req.Txs {
		if !blockchain.IsCoinbaseTx(tx) {
			hasTransactions = true
			break
		}
	}

	if !hasTransactions && !s.blockIntervalElapsedLocked() {
		return nil, status.Error(codes.FailedPrecondition, "block interval has not elapsed")
	}

	if err := s.validateBlockTxsLocked(req, true); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	included := make(map[string]bool, len(req.Txs))
	for _, tx := range req.Txs {
		if !blockchain.IsCoinbaseTx(tx) {
			included[tx.Hash] = true
		}
	}

	nextPending := newPendingBlock(req.Hash, s.difficulty)
	for _, tx := range s.pendingBlock.Txs {
		if !included[tx.Hash] {
			nextPending.Txs = append(nextPending.Txs, tx)
		}
	}

	nextChain := make([]*pb.Block, len(s.chain)+1)
	copy(nextChain, s.chain)
	nextChain[len(s.chain)] = req

	if err := s.persistBlockLocked(uint64(len(s.chain)), req, nextPending); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to persist block: %v", err)
	}

	s.chain = nextChain
	s.pendingBlock = nextPending

	go s.broadcastBlock(req)

	return &pb.BlockResponse{
		Block: req,
	}, nil
}

func (s *server) hasBlockLocked(hash string) bool {
	for _, block := range s.chain {
		if block.Hash == hash {
			return true
		}
	}

	return false
}

func (s *server) pruneInvalidPendingLocked() error {
	if len(s.pendingBlock.Txs) == 0 {
		return nil
	}

	balances := make(map[string]int64)

	balanceOf := func(address string) int64 {
		if balance, ok := balances[address]; ok {
			return balance
		}

		balance := s.balanceLocked(address)
		balances[address] = balance

		return balance
	}

	kept := make([]*pb.Tx, 0, len(s.pendingBlock.Txs))

	for _, tx := range s.pendingBlock.Txs {
		from := blockchain.NormalizeAddress(tx.FromAddress)

		if balanceOf(from) < tx.Amount+tx.Fee {
			continue
		}

		balances[from] -= tx.Amount + tx.Fee
		kept = append(kept, tx)
	}

	if len(kept) == len(s.pendingBlock.Txs) {
		return nil
	}

	next := proto.Clone(s.pendingBlock).(*pb.Block)
	next.Txs = kept

	if err := s.persistPendingLocked(next); err != nil {
		return err
	}

	s.pendingBlock = next

	return nil
}

func (s *server) SubmitBlock(ctx context.Context, req *pb.Block) (*pb.SubmitBlockResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "block is required")
	}

	if err := blockchain.IsValidBlock(req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.hasBlockLocked(req.Hash) {
		return &pb.SubmitBlockResponse{Accepted: false}, nil
	}

	latestBlock := s.getLatestBlock()

	if req.PreviousHash != latestBlock.Hash {
		go s.syncAllPeers()

		return &pb.SubmitBlockResponse{Accepted: false}, nil
	}

	if req.Difficulty != s.difficulty {
		return nil, status.Error(codes.InvalidArgument, "invalid difficulty")
	}

	if req.Timestamp < latestBlock.Timestamp {
		return nil, status.Error(codes.InvalidArgument, "invalid timestamp")
	}

	if err := s.validateBlockTxsLocked(req, false); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	included := make(map[string]bool, len(req.Txs))
	for _, tx := range req.Txs {
		if !blockchain.IsCoinbaseTx(tx) {
			included[tx.Hash] = true
		}
	}

	nextPending := newPendingBlock(req.Hash, s.difficulty)
	for _, tx := range s.pendingBlock.Txs {
		if !included[tx.Hash] {
			nextPending.Txs = append(nextPending.Txs, tx)
		}
	}

	nextChain := make([]*pb.Block, len(s.chain)+1)
	copy(nextChain, s.chain)
	nextChain[len(s.chain)] = req

	if err := s.persistBlockLocked(uint64(len(s.chain)), req, nextPending); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to persist peer block: %v", err)
	}

	s.chain = nextChain
	s.pendingBlock = nextPending

	if err := s.pruneInvalidPendingLocked(); err != nil {
		log.Printf("failed to prune pending transactions after peer block: %v", err)
	}

	go s.broadcastBlock(req)

	return &pb.SubmitBlockResponse{Accepted: true}, nil
}

func (s *server) GetTxByHash(ctx context.Context, req *pb.HashRequest) (*pb.Tx, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, block := range s.chain {
		for _, tx := range block.Txs {
			if tx.Hash == req.Hash {
				return tx, nil
			}
		}
	}

	return nil, status.Error(codes.NotFound, "transaction not found")
}

func (s *server) GetBlockToMine(ctx context.Context, req *pb.Empty) (*pb.BlockToMineResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.pruneExpiredPendingLocked(); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to prune expired transactions: %v", err)
	}

	if !s.canMineLocked() {
		return nil, status.Error(codes.FailedPrecondition, "block interval has not elapsed")
	}

	return &pb.BlockToMineResponse{
		Block:  sortedPendingBlock(s.pendingBlock),
		Reward: config.BlockReward(int64(len(s.chain)), s.miningReward) + pendingFees(s.pendingBlock),
	}, nil
}

func sortedPendingBlock(pending *pb.Block) *pb.Block {
	block := proto.Clone(pending).(*pb.Block)

	sort.SliceStable(block.Txs, func(i, j int) bool {
		return block.Txs[i].Fee > block.Txs[j].Fee
	})

	return block
}

func pendingFees(pending *pb.Block) int64 {
	total := int64(0)

	for _, tx := range pending.Txs {
		if !blockchain.IsCoinbaseTx(tx) {
			total += tx.Fee
		}
	}

	return total
}

func (s *server) SendTx(ctx context.Context, req *pb.Tx) (*pb.TxResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "transaction is required")
	}

	now := blockchain.NowTimestamp()

	if req.Timestamp < now-int64(config.MaxTxAge) {
		return nil, status.Error(codes.InvalidArgument, "transaction has expired")
	}

	if req.Timestamp > now+int64(config.MaxTxFutureDrift) {
		return nil, status.Error(codes.InvalidArgument, "transaction timestamp is too far in the future")
	}

	if err := blockchain.IsValidTx(req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, tx := range s.pendingBlock.Txs {
		if tx.Hash == req.Hash {
			return nil, status.Error(codes.AlreadyExists, "transaction is already pending")
		}
	}

	for _, block := range s.chain {
		for _, tx := range block.Txs {
			if tx.Hash == req.Hash {
				return nil, status.Error(codes.AlreadyExists, "transaction is already in the chain")
			}
		}
	}

	balance := s.balanceLocked(req.FromAddress)
	pendingForSender := 0

	for _, tx := range s.pendingBlock.Txs {
		if blockchain.AddressesEqual(tx.FromAddress, req.FromAddress) {
			pendingForSender++
			balance -= tx.Amount + tx.Fee
		}
	}

	maxPending := s.maxPendingPerAccount
	if maxPending <= 0 {
		maxPending = config.MaxPendingTxsPerAccount
	}

	if pendingForSender >= maxPending {
		return nil, status.Error(codes.ResourceExhausted, "too many pending transactions for this account")
	}

	if balance < req.Amount+req.Fee {
		return nil, status.Error(codes.FailedPrecondition, "insufficient balance")
	}

	pendingTxs := append([]*pb.Tx(nil), s.pendingBlock.Txs...)

	maxPendingTotal := s.maxPendingTxs
	if maxPendingTotal <= 0 {
		maxPendingTotal = config.MaxPendingTxs
	}

	if len(pendingTxs) >= maxPendingTotal {
		victim := -1
		lowestFee := int64(0)

		for i, tx := range pendingTxs {
			if victim == -1 || tx.Fee < lowestFee {
				victim = i
				lowestFee = tx.Fee
			}
		}

		if victim == -1 || req.Fee <= lowestFee {
			return nil, status.Error(codes.ResourceExhausted, "transaction pool is full; fee is too low")
		}

		pendingTxs = append(pendingTxs[:victim], pendingTxs[victim+1:]...)
	}

	nextPending := proto.Clone(s.pendingBlock).(*pb.Block)
	nextPending.Txs = append(pendingTxs, req)

	if err := s.persistPendingLocked(nextPending); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to persist transaction: %v", err)
	}

	s.pendingBlock = nextPending

	go s.broadcastTx(req)

	return &pb.TxResponse{
		TxHash: req.Hash,
		Status: pb.TxResponse_PENDING,
	}, nil
}

func (s *server) GetBalance(ctx context.Context, req *pb.AddressRequest) (*pb.BalanceResponse, error) {
	if req == nil || !blockchain.IsValidAddress(req.Address) {
		return nil, status.Error(codes.InvalidArgument, "invalid address")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return &pb.BalanceResponse{
		Balance: s.balanceLocked(req.Address),
	}, nil
}

func (s *server) GetAccount(ctx context.Context, req *pb.AddressRequest) (*pb.AccountResponse, error) {
	if req == nil || !blockchain.IsValidAddress(req.Address) {
		return nil, status.Error(codes.InvalidArgument, "invalid address")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	balance := s.balanceLocked(req.Address)
	pending := int64(0)

	for _, tx := range s.pendingBlock.Txs {
		if !blockchain.IsCoinbaseTx(tx) && blockchain.AddressesEqual(tx.FromAddress, req.Address) {
			pending += tx.Amount + tx.Fee
		}
	}

	available := balance - pending
	if available < 0 {
		available = 0
	}

	return &pb.AccountResponse{
		Balance:   balance,
		Pending:   pending,
		Available: available,
	}, nil
}

func accountTxFor(tx *pb.Tx, block *pb.Block, height int64, pending bool, address string) *pb.AccountTx {
	from := blockchain.NormalizeAddress(tx.FromAddress)
	to := blockchain.NormalizeAddress(tx.ToAddress)
	address = blockchain.NormalizeAddress(address)

	direction := ""

	switch {
	case blockchain.IsCoinbaseTx(tx):
		if to != address {
			return nil
		}
		direction = "mined"
	case from == address && to == address:
		direction = "self"
	case from == address:
		direction = "sent"
	case to == address:
		direction = "received"
	default:
		return nil
	}

	entry := &pb.AccountTx{
		Hash:        tx.Hash,
		FromAddress: tx.FromAddress,
		ToAddress:   tx.ToAddress,
		Amount:      tx.Amount,
		Fee:         tx.Fee,
		Timestamp:   tx.Timestamp,
		Direction:   direction,
		Pending:     pending,
	}

	if block != nil {
		entry.BlockHash = block.Hash
		entry.BlockHeight = height
	}

	return entry
}

func (s *server) ListAccountTransactions(ctx context.Context, req *pb.AccountTxRequest) (*pb.AccountTxResponse, error) {
	if req == nil || !blockchain.IsValidAddress(req.Address) {
		return nil, status.Error(codes.InvalidArgument, "invalid address")
	}

	limit := int(req.Limit)
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	offset := int(req.Offset)
	if offset < 0 {
		offset = 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entries := make([]*pb.AccountTx, 0)

	for height := len(s.chain) - 1; height >= 0; height-- {
		block := s.chain[height]

		for _, tx := range block.Txs {
			if entry := accountTxFor(tx, block, int64(height), false, req.Address); entry != nil {
				entries = append(entries, entry)
			}
		}
	}

	for i := len(s.pendingBlock.Txs) - 1; i >= 0; i-- {
		if entry := accountTxFor(s.pendingBlock.Txs[i], nil, 0, true, req.Address); entry != nil {
			entries = append(entries, entry)
		}
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Pending != entries[j].Pending {
			return entries[i].Pending
		}
		if entries[i].Timestamp != entries[j].Timestamp {
			return entries[i].Timestamp > entries[j].Timestamp
		}
		if entries[i].BlockHeight != entries[j].BlockHeight {
			return entries[i].BlockHeight > entries[j].BlockHeight
		}

		return entries[i].Hash < entries[j].Hash
	})

	total := len(entries)

	if offset >= total {
		entries = nil
	} else {
		entries = entries[offset:]
		if len(entries) > limit {
			entries = entries[:limit]
		}
	}

	return &pb.AccountTxResponse{
		Transactions: entries,
		Total:        int32(total),
	}, nil
}
