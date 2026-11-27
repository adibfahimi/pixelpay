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
	// proof of work. It is intentionally low so the demo chain stays usable.
	DefaultDifficulty = int64(4)

	// MaxDifficulty bounds the amount of work a block may require and keeps
	// target calculations within the 256-bit hash space.
	MaxDifficulty = int64(64)

	// DefaultMiningReward is paid to the miner through the coinbase transaction.
	DefaultMiningReward = int64(50)

	// MaxPendingTxs limits the size of the transaction pool.
	MaxPendingTxs = 1000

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
