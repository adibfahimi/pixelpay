package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/config"
	"github.com/adibfahimi/pixelpay/utils"
)

const stateVersion = 3

type persistentState struct {
	Version      int         `json:"version"`
	Difficulty   int64       `json:"difficulty"`
	MiningReward int64       `json:"miningReward"`
	Chain        []*pb.Block `json:"chain"`
	Pending      *pb.Block   `json:"pending,omitempty"`
}

func newServer(chainFile string) (*server, error) {
	return newServerWithDifficulty(chainFile, config.DefaultDifficulty)
}

func newServerWithDifficulty(chainFile string, difficulty int64) (*server, error) {
	if difficulty < 1 || difficulty > config.MaxDifficulty {
		return nil, fmt.Errorf("invalid difficulty %d", difficulty)
	}

	s := &server{
		difficulty:       difficulty,
		miningReward:     config.DefaultMiningReward,
		minBlockInterval: config.MinBlockInterval,
		chainFile:        chainFile,
	}

	if err := s.loadState(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *server) initGenesis() {
	genesis := &pb.Block{
		Txs:        []*pb.Tx{},
		Timestamp:  time.Now().Unix(),
		Nonce:      1,
		Difficulty: s.difficulty,
	}
	genesis.Hash = utils.CalculateBlockHash(genesis)

	s.chain = []*pb.Block{genesis}
	s.pendingBlock = newPendingBlock(genesis.Hash, s.difficulty)
}

func (s *server) loadState() error {
	if s.chainFile == "" {
		s.initGenesis()
		return nil
	}

	data, err := os.ReadFile(s.chainFile)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read chain file %s: %w", s.chainFile, err)
		}

		s.initGenesis()

		return s.saveStateLocked(s.chain, s.pendingBlock)
	}

	var state persistentState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("decode chain file %s: %w", s.chainFile, err)
	}

	if state.Version != stateVersion {
		return fmt.Errorf("unsupported chain state version %d in %s (want %d); remove the file to start a new chain", state.Version, s.chainFile, stateVersion)
	}

	if state.Difficulty > 0 {
		s.difficulty = state.Difficulty
	}

	if state.MiningReward > 0 {
		s.miningReward = state.MiningReward
	}

	if s.difficulty < 1 || s.difficulty > config.MaxDifficulty {
		return fmt.Errorf("chain file %s has invalid difficulty %d", s.chainFile, s.difficulty)
	}

	if s.miningReward <= 0 {
		return fmt.Errorf("chain file %s has invalid mining reward %d", s.chainFile, s.miningReward)
	}

	if len(state.Chain) == 0 {
		s.initGenesis()

		return s.saveStateLocked(s.chain, s.pendingBlock)
	}

	if err := validateChain(state.Chain, s.difficulty, s.miningReward); err != nil {
		return fmt.Errorf("validate chain file %s: %w", s.chainFile, err)
	}

	s.chain = state.Chain

	pending, err := s.restorePendingBlock(state.Pending)
	if err != nil {
		return fmt.Errorf("validate pending block in %s: %w", s.chainFile, err)
	}

	s.pendingBlock = pending

	return nil
}

func validateChain(chain []*pb.Block, difficulty int64, miningReward int64) error {
	genesis := chain[0]

	if genesis.PreviousHash != "" {
		return fmt.Errorf("genesis block has a previous hash")
	}

	if len(genesis.Txs) != 0 {
		return fmt.Errorf("genesis block contains transactions")
	}

	if genesis.Difficulty != difficulty {
		return fmt.Errorf("genesis block difficulty is %d, want %d", genesis.Difficulty, difficulty)
	}

	if genesis.Hash != utils.CalculateBlockHash(genesis) {
		return fmt.Errorf("genesis block hash is invalid")
	}

	balances := make(map[string]int64)

	for i := 1; i < len(chain); i++ {
		block := chain[i]
		previous := chain[i-1]

		if block.PreviousHash != previous.Hash {
			return fmt.Errorf("block %d: previous hash does not match", i)
		}

		if block.Timestamp < previous.Timestamp {
			return fmt.Errorf("block %d: timestamp went backwards", i)
		}

		if block.Difficulty != difficulty {
			return fmt.Errorf("block %d: difficulty is %d, want %d", i, block.Difficulty, difficulty)
		}

		if err := utils.IsValidBlock(block); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}

		coinbaseCount := 0

		for _, tx := range block.Txs {
			to := utils.NormalizeAddress(tx.ToAddress)

			if utils.IsCoinbaseTx(tx) {
				coinbaseCount++

				if coinbaseCount > 1 {
					return fmt.Errorf("block %d: multiple coinbase transactions", i)
				}

				expectedReward := config.BlockReward(int64(i), miningReward)
				if tx.Amount != expectedReward {
					return fmt.Errorf("block %d: coinbase amount is %d, want %d", i, tx.Amount, expectedReward)
				}

				balances[to] += tx.Amount
				continue
			}

			from := utils.NormalizeAddress(tx.FromAddress)

			if balances[from] < tx.Amount {
				return fmt.Errorf("block %d: negative balance for %s", i, from)
			}

			balances[from] -= tx.Amount
			balances[to] += tx.Amount
		}
	}

	return nil
}

func (s *server) restorePendingBlock(pending *pb.Block) (*pb.Block, error) {
	latest := s.getLatestBlock()

	if pending == nil {
		return newPendingBlock(latest.Hash, s.difficulty), nil
	}

	if pending.PreviousHash != latest.Hash {
		return nil, fmt.Errorf("pending block previous hash does not match the chain tip")
	}

	if pending.Difficulty != s.difficulty {
		return nil, fmt.Errorf("pending block difficulty is %d, want %d", pending.Difficulty, s.difficulty)
	}

	restored := newPendingBlock(latest.Hash, s.difficulty)
	restored.Timestamp = pending.Timestamp

	if restored.Timestamp < latest.Timestamp {
		restored.Timestamp = time.Now().Unix()
	}

	known := make(map[string]bool)

	for _, block := range s.chain {
		for _, tx := range block.Txs {
			known[tx.Hash] = true
		}
	}

	now := utils.NowTimestamp()

	for _, tx := range pending.Txs {
		if utils.IsCoinbaseTx(tx) || known[tx.Hash] {
			continue
		}

		if tx.Timestamp < now-int64(config.MaxTxAge) || tx.Timestamp > now+int64(config.MaxTxFutureDrift) {
			continue
		}

		if err := utils.IsValidTx(tx); err != nil {
			return nil, err
		}

		known[tx.Hash] = true
		restored.Txs = append(restored.Txs, tx)
	}

	return restored, nil
}

func (s *server) saveStateLocked(chain []*pb.Block, pending *pb.Block) error {
	if s.chainFile == "" {
		return nil
	}

	state := persistentState{
		Version:      stateVersion,
		Difficulty:   s.difficulty,
		MiningReward: s.miningReward,
		Chain:        chain,
		Pending:      pending,
	}

	data, err := json.MarshalIndent(&state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode chain state: %w", err)
	}

	data = append(data, '\n')

	if err := writeFileAtomic(s.chainFile, data, 0o644); err != nil {
		return fmt.Errorf("write chain file %s: %w", s.chainFile, err)
	}

	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	file, err := os.CreateTemp(dir, ".chain-*.tmp")
	if err != nil {
		return err
	}

	name := file.Name()

	defer func() {
		if name != "" {
			os.Remove(name)
		}
	}()

	if err := file.Chmod(perm); err != nil {
		file.Close()
		return err
	}

	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}

	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	if err := os.Rename(name, path); err != nil {
		return err
	}

	name = ""

	return nil
}
