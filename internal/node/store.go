package node

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	bolt "go.etcd.io/bbolt"
	"google.golang.org/protobuf/proto"
)

const stateVersion = 5

var (
	metaBucket    = []byte("meta")
	blocksBucket  = []byte("blocks")
	pendingBucket = []byte("pending")

	versionKey    = []byte("version")
	difficultyKey = []byte("difficulty")
	rewardKey     = []byte("mining_reward")
	pendingKey    = []byte("pending")
)

func blockKey(height uint64) []byte {
	key := make([]byte, 8)
	binary.BigEndian.PutUint64(key, height)

	return key
}

func uint64Bytes(value uint64) []byte {
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, value)

	return data
}

func bytesUint64(data []byte) uint64 {
	if len(data) != 8 {
		return 0
	}

	return binary.BigEndian.Uint64(data)
}

func newServer(chainFile string) (*server, error) {
	return newServerWithDifficulty(chainFile, config.DefaultDifficulty)
}

func newServerWithDifficulty(chainFile string, difficulty int64) (*server, error) {
	if difficulty < 1 || difficulty > config.MaxDifficulty {
		return nil, fmt.Errorf("invalid difficulty %d", difficulty)
	}

	s := &server{
		difficulty:           difficulty,
		miningReward:         config.DefaultMiningReward,
		minBlockInterval:     config.MinBlockInterval,
		maxPendingPerAccount: config.MaxPendingTxsPerAccount,
		maxPendingTxs:        config.MaxPendingTxs,
		chainFile:            chainFile,
	}

	if err := s.loadState(); err != nil {
		if s.db != nil {
			s.db.Close()
			s.db = nil
		}

		return nil, err
	}

	return s, nil
}

func (s *server) Close() error {
	if s.db == nil {
		return nil
	}

	err := s.db.Close()
	s.db = nil

	return err
}

func (s *server) initGenesis() {
	genesis := &pb.Block{
		Txs:        []*pb.Tx{},
		Timestamp:  time.Now().Unix(),
		Nonce:      1,
		Difficulty: s.difficulty,
	}
	genesis.Hash = blockchain.CalculateBlockHash(genesis)

	s.chain = []*pb.Block{genesis}
	s.pendingBlock = newPendingBlock(genesis.Hash, s.difficulty)
}

func (s *server) loadState() error {
	if s.chainFile == "" {
		s.initGenesis()
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(s.chainFile), 0o755); err != nil {
		return fmt.Errorf("create chain directory: %w", err)
	}

	db, err := bolt.Open(s.chainFile, 0o600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return fmt.Errorf("open chain database %s: %w", s.chainFile, err)
	}

	s.db = db

	if err := db.Update(func(tx *bolt.Tx) error {
		if _, err := tx.CreateBucketIfNotExists(metaBucket); err != nil {
			return err
		}
		if _, err := tx.CreateBucketIfNotExists(blocksBucket); err != nil {
			return err
		}

		_, err := tx.CreateBucketIfNotExists(pendingBucket)

		return err
	}); err != nil {
		return fmt.Errorf("initialize chain database: %w", err)
	}

	var version uint64
	var storedDifficulty int64
	var storedReward int64

	if err := db.View(func(tx *bolt.Tx) error {
		meta := tx.Bucket(metaBucket)
		version = bytesUint64(meta.Get(versionKey))
		storedDifficulty = int64(bytesUint64(meta.Get(difficultyKey)))
		storedReward = int64(bytesUint64(meta.Get(rewardKey)))

		return nil
	}); err != nil {
		return fmt.Errorf("read chain metadata: %w", err)
	}

	if version == 0 {
		s.initGenesis()

		return s.saveGenesisLocked()
	}

	if version != stateVersion {
		return fmt.Errorf("unsupported chain database version %d in %s (want %d); remove the file to start a new chain",
			version, s.chainFile, stateVersion)
	}

	if storedDifficulty > 0 {
		s.difficulty = storedDifficulty
	}

	if storedReward > 0 {
		s.miningReward = storedReward
	}

	if s.difficulty < 1 || s.difficulty > config.MaxDifficulty {
		return fmt.Errorf("chain database %s has invalid difficulty %d", s.chainFile, s.difficulty)
	}

	if s.miningReward <= 0 {
		return fmt.Errorf("chain database %s has invalid mining reward %d", s.chainFile, s.miningReward)
	}

	var chain []*pb.Block

	if err := db.View(func(tx *bolt.Tx) error {
		blocks := tx.Bucket(blocksBucket)
		cursor := blocks.Cursor()

		for key, value := cursor.First(); key != nil; key, value = cursor.Next() {
			var block pb.Block
			if err := json.Unmarshal(value, &block); err != nil {
				return fmt.Errorf("decode block %x: %w", key, err)
			}

			chain = append(chain, &block)
		}

		return nil
	}); err != nil {
		return err
	}

	if len(chain) == 0 {
		s.initGenesis()

		return s.saveGenesisLocked()
	}

	if err := validateChain(chain, s.difficulty, s.miningReward); err != nil {
		return fmt.Errorf("validate chain database %s: %w", s.chainFile, err)
	}

	s.chain = chain

	var pending *pb.Block

	if err := db.View(func(tx *bolt.Tx) error {
		value := tx.Bucket(pendingBucket).Get(pendingKey)
		if value == nil {
			return nil
		}

		var block pb.Block
		if err := json.Unmarshal(value, &block); err != nil {
			return fmt.Errorf("decode pending block: %w", err)
		}

		pending = &block

		return nil
	}); err != nil {
		return err
	}

	restored, err := s.restorePendingBlock(pending)
	if err != nil {
		return fmt.Errorf("validate pending block: %w", err)
	}

	s.pendingBlock = restored

	return nil
}

func (s *server) saveGenesisLocked() error {
	if s.db == nil {
		return nil
	}

	blockData, err := json.Marshal(s.chain[0])
	if err != nil {
		return fmt.Errorf("encode genesis block: %w", err)
	}

	pendingData, err := json.Marshal(s.pendingBlock)
	if err != nil {
		return fmt.Errorf("encode pending block: %w", err)
	}

	return s.db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(metaBucket)

		if err := meta.Put(versionKey, uint64Bytes(uint64(stateVersion))); err != nil {
			return err
		}
		if err := meta.Put(difficultyKey, uint64Bytes(uint64(s.difficulty))); err != nil {
			return err
		}
		if err := meta.Put(rewardKey, uint64Bytes(uint64(s.miningReward))); err != nil {
			return err
		}
		if err := tx.Bucket(blocksBucket).Put(blockKey(0), blockData); err != nil {
			return err
		}

		return tx.Bucket(pendingBucket).Put(pendingKey, pendingData)
	})
}

func (s *server) persistBlockLocked(height uint64, block *pb.Block, pending *pb.Block) error {
	if s.db == nil {
		return nil
	}

	blockData, err := json.Marshal(block)
	if err != nil {
		return fmt.Errorf("encode block: %w", err)
	}

	pendingData, err := json.Marshal(pending)
	if err != nil {
		return fmt.Errorf("encode pending block: %w", err)
	}

	return s.db.Update(func(tx *bolt.Tx) error {
		if err := tx.Bucket(blocksBucket).Put(blockKey(height), blockData); err != nil {
			return err
		}

		return tx.Bucket(pendingBucket).Put(pendingKey, pendingData)
	})
}

func (s *server) adoptChainLocked(chain []*pb.Block, difficulty int64) (bool, error) {
	if len(chain) == 0 {
		return false, nil
	}

	if err := validateChain(chain, difficulty, s.miningReward); err != nil {
		return false, err
	}

	if len(chain) < len(s.chain) {
		return false, nil
	}

	if len(chain) == len(s.chain) {
		localTip := s.getLatestBlock().Hash
		peerTip := chain[len(chain)-1].Hash

		if peerTip >= localTip {
			return false, nil
		}
	}

	pending := newPendingBlock(chain[len(chain)-1].Hash, difficulty)

	if s.db != nil {
		blockData := make([][]byte, len(chain))

		for i, block := range chain {
			data, err := json.Marshal(block)
			if err != nil {
				return false, fmt.Errorf("encode block: %w", err)
			}

			blockData[i] = data
		}

		pendingData, err := json.Marshal(pending)
		if err != nil {
			return false, fmt.Errorf("encode pending block: %w", err)
		}

		if err := s.db.Update(func(tx *bolt.Tx) error {
			if err := tx.DeleteBucket(blocksBucket); err != nil {
				return err
			}

			blocks, err := tx.CreateBucket(blocksBucket)
			if err != nil {
				return err
			}

			for i, data := range blockData {
				if err := blocks.Put(blockKey(uint64(i)), data); err != nil {
					return err
				}
			}

			meta := tx.Bucket(metaBucket)

			if err := meta.Put(versionKey, uint64Bytes(uint64(stateVersion))); err != nil {
				return err
			}
			if err := meta.Put(difficultyKey, uint64Bytes(uint64(difficulty))); err != nil {
				return err
			}
			if err := meta.Put(rewardKey, uint64Bytes(uint64(s.miningReward))); err != nil {
				return err
			}

			return tx.Bucket(pendingBucket).Put(pendingKey, pendingData)
		}); err != nil {
			return false, err
		}
	}

	s.chain = chain
	s.difficulty = difficulty
	s.pendingBlock = pending

	return true, nil
}

func (s *server) persistPendingLocked(pending *pb.Block) error {
	if s.db == nil {
		return nil
	}

	pendingData, err := json.Marshal(pending)
	if err != nil {
		return fmt.Errorf("encode pending block: %w", err)
	}

	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(pendingBucket).Put(pendingKey, pendingData)
	})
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

	if genesis.Hash != blockchain.CalculateBlockHash(genesis) {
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

		if err := blockchain.IsValidBlock(block); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}

		coinbaseCount := 0
		totalFees := int64(0)

		for _, tx := range block.Txs {
			if !blockchain.IsCoinbaseTx(tx) {
				totalFees += tx.Fee
			}
		}

		expectedReward := config.BlockReward(int64(i), miningReward) + totalFees

		for _, tx := range block.Txs {
			to := blockchain.NormalizeAddress(tx.ToAddress)

			if blockchain.IsCoinbaseTx(tx) {
				coinbaseCount++

				if coinbaseCount > 1 {
					return fmt.Errorf("block %d: multiple coinbase transactions", i)
				}

				if tx.Amount != expectedReward {
					return fmt.Errorf("block %d: coinbase amount is %d, want %d", i, tx.Amount, expectedReward)
				}

				balances[to] += tx.Amount
				continue
			}

			from := blockchain.NormalizeAddress(tx.FromAddress)

			if balances[from] < tx.Amount+tx.Fee {
				return fmt.Errorf("block %d: negative balance for %s", i, from)
			}

			balances[from] -= tx.Amount + tx.Fee
			balances[to] += tx.Amount
		}
	}

	return nil
}

func (s *server) pruneExpiredPendingLocked() (bool, error) {
	if s.pendingBlock == nil || len(s.pendingBlock.Txs) == 0 {
		return false, nil
	}

	now := blockchain.NowTimestamp()
	kept := make([]*pb.Tx, 0, len(s.pendingBlock.Txs))

	for _, tx := range s.pendingBlock.Txs {
		if tx.Timestamp < now-int64(config.MaxTxAge) || tx.Timestamp > now+int64(config.MaxTxFutureDrift) {
			continue
		}

		kept = append(kept, tx)
	}

	if len(kept) == len(s.pendingBlock.Txs) {
		return false, nil
	}

	next := proto.Clone(s.pendingBlock).(*pb.Block)
	next.Txs = kept

	if err := s.persistPendingLocked(next); err != nil {
		return false, err
	}

	s.pendingBlock = next

	return true, nil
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

	now := blockchain.NowTimestamp()

	for _, tx := range pending.Txs {
		if blockchain.IsCoinbaseTx(tx) || known[tx.Hash] {
			continue
		}

		if tx.Timestamp < now-int64(config.MaxTxAge) || tx.Timestamp > now+int64(config.MaxTxFutureDrift) {
			continue
		}

		if err := blockchain.IsValidTx(tx); err != nil {
			return nil, err
		}

		known[tx.Hash] = true
		restored.Txs = append(restored.Txs, tx)
	}

	return restored, nil
}
