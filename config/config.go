package config

import (
	"math"
	"time"
)

const (
	// ChainID domain-separates signatures and hashes from other networks.
	ChainID = "pixelpay-v1"

	// MaxTxAge is how old a transaction may be when it is submitted.
	MaxTxAge = 24 * time.Hour

	// MaxTxFutureDrift is how far in the future a transaction timestamp may be.
	MaxTxFutureDrift = 10 * time.Minute

	// MaxNonce is the highest nonce a miner will try before giving up.
	MaxNonce = int64(math.MaxInt64)

	// DefaultDifficulty is the number of leading zero bits required by the
	// proof of work.
	DefaultDifficulty = int64(20)

	// MaxDifficulty bounds the amount of work a block may require and keeps
	// target calculations within the 256-bit hash space.
	MaxDifficulty = int64(64)

	// DefaultMiningReward is the initial block reward.
	DefaultMiningReward = int64(50)

	// RewardHalvingInterval is the number of blocks between reward halvings.
	RewardHalvingInterval = int64(10_000)

	// MaxPendingTxs limits the size of the transaction pool.
	MaxPendingTxs = 1000

	// MaxPendingTxsPerAccount limits how many transactions one account may
	// keep in the pool at once.
	MaxPendingTxsPerAccount = 100

	// MinTxFee is the minimum fee a transaction must pay.
	MinTxFee = int64(1)

	// MaxBlockFutureDrift is the maximum number of seconds a block timestamp
	// may be ahead of the node clock.
	MaxBlockFutureDrift = int64(120)

	// MinBlockInterval is the minimum number of seconds between empty blocks.
	// Blocks that contain user transactions are not delayed.
	MinBlockInterval = int64(5)

	// MaxGRPCMessageSize is the largest gRPC message the node accepts or sends.
	MaxGRPCMessageSize = 4 << 20 // 4 MiB

	// RateLimitPerSecond is the sustained request rate allowed per client IP.
	RateLimitPerSecond = 100.0

	// RateLimitBurst is the maximum burst of requests allowed per client IP.
	RateLimitBurst = 200
)

// BlockReward returns the coinbase reward for a block at the given height.
// The reward starts at initialReward and halves every RewardHalvingInterval
// blocks until it reaches zero.
func BlockReward(height int64, initialReward int64) int64 {
	if height < 1 || initialReward <= 0 {
		return 0
	}

	halvings := (height - 1) / RewardHalvingInterval
	if halvings >= 63 {
		return 0
	}

	reward := initialReward >> uint(halvings)
	if reward < 1 {
		return 0
	}

	return reward
}
