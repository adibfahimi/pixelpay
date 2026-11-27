<div align="center">

# PixelPay

**A compact, end-to-end blockchain you can actually run on your laptop.**

Node · Wallet · Miner · Proof of Work · Fees · Persistence · TLS · Peer Gossip

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![gRPC](https://img.shields.io/badge/gRPC-1.85-244c5a?logo=grpc&logoColor=white)](https://grpc.io)
[![BoltDB](https://img.shields.io/badge/Storage-BoltDB-1f6feb)](https://github.com/etcd-io/bbolt)
[![Wails](https://img.shields.io/badge/Desktop-Wails-DF0000?logo=wails&logoColor=white)](https://wails.io)
[![Status](https://img.shields.io/badge/status-active-brightgreen)](#roadmap)

[Quick Start](#quick-start) · [Architecture](#architecture) · [CLI Reference](#cli-reference) · [gRPC API](#grpc-api) · [Security](#security-model--limitations)

</div>

---

PixelPay is a small, full-stack blockchain implementation written in Go. It is
designed to be understandable, runnable, and testable: a real gRPC node, a
signed-transaction wallet, a proof-of-work miner, persistent storage, a fee
market, TLS/token authentication, and multi-node gossip.

It is **not** production money. It is a clean reference implementation for
learning how the pieces fit together.

## Table of Contents

- [Features](#features)
- [Architecture](#architecture)
- [Quick Start](#quick-start)
- [How It Works](#how-it-works)
- [CLI Reference](#cli-reference)
- [Wallet Security](#wallet-security)
- [Networking](#networking)
- [Docker](#docker)
- [gRPC API](#grpc-api)
- [Configuration Defaults](#configuration-defaults)
- [Project Layout](#project-layout)
- [Development](#development)
- [Security Model & Limitations](#security-model--limitations)
- [Roadmap](#roadmap)
- [Contributing](#contributing)

## Features

- **Proof-of-work chain** with a 20-bit default difficulty, Merkle-rooted blocks,
  deterministic chain validation, and canonical block hashing.
- **Signed transactions** using Ethereum-style secp256k1 key recovery. Hashes are
  domain-separated with a chain ID and include a random nonce.
- **A real fee market**: every transaction pays a minimum fee, miners order the
  mempool by fee, collect fees in the coinbase, and evict the lowest-fee
  transaction when the pool is full.
- **Wallet security**: `0600` files, optional Argon2id + AES-256-GCM encryption,
  a creation lock, and explicit export/import commands.
- **Durable storage**: the chain and mempool live in a BoltDB database and are
  validated again on startup.
- **Peer networking**: repeatable `-peer` flags, transaction/block gossip,
  longest-chain sync, and deterministic equal-height fork resolution.
- **Desktop wallet**: a Wails GUI for creating/unlocking wallets, balances,
  sending, transaction status, history, encrypted backups, and connection settings.
- **Operational guardrails**: loopback-only default, TLS + bearer-token auth for
  public listening, per-IP rate limiting, message-size caps, and transaction
  expiry.

## Architecture

```mermaid
graph LR
    W[Wallet CLI] -->|gRPC| N[Node]
    M[Solo Miner] -->|gRPC| N
    N <-->|Block & tx gossip| P1[Peer node]
    N <-->|Block & tx gossip| P2[Peer node]
    N --> DB[(BoltDB)]
    N -->|validated chain| W
```

The three main components are:

| Component | Responsibility |
|---|---|
| **Node** | Validates transactions and blocks, maintains the mempool and chain, persists state, serves gRPC, and gossips with peers |
| **Wallet** | Creates and stores keys, signs transactions, displays balances, checks transaction status, and supports encrypted backups |
| **Miner** | Fetches a pending block, mines the proof of work, adds the coinbase reward, and submits the block |

## Quick Start

### Prerequisites

- Go **1.27+**
- Git
- Optional: Docker for the container workflow

### 1. Clone and build

```bash
git clone https://github.com/adibfahimi/pixelpay.git
cd pixelpay

go build -o pixelpay-node ./cmd/node
go build -o pixelpay-wallet ./cmd/wallet
go build -o pixelpay-miner ./cmd/miner
```

### 2. Start the node

```bash
./pixelpay-node
```

The node listens on `127.0.0.1:3000` and stores its chain in
`pixelpay-chain.db`.

### 3. Create a wallet

Run each wallet in its own directory so `wallet.json` files do not collide.

```bash
mkdir -p alice && cd alice
../pixelpay-wallet -address
```

Save the printed address — it is the address you mine to and share with senders.

```bash
../pixelpay-wallet -balance
# Address: 0x...
# Your balance is: 0 PXL
```

### 4. Start mining

```bash
cd ..
./pixelpay-miner -node localhost:3000 -address <alice-address>
```

The miner earns the block reward plus transaction fees. Empty blocks are
rate-limited to one every five seconds; blocks containing transactions are mined
immediately.

### 5. Send a payment

In a second wallet directory:

```bash
mkdir -p bob && cd bob
../pixelpay-wallet -address
```

Send from Alice to Bob:

```bash
cd ../alice
../pixelpay-wallet -send \
  -receiver <bob-address> \
  -amount 10 \
  -fee 1
```

The wallet prints the transaction hash and a `-status` command:

```text
Transaction submitted to the mempool (pending): 0x...
Check confirmation with: pixelpay-wallet -status 0x...
```

Check it at any time:

```bash
../pixelpay-wallet -status 0x...
# Transaction 0x...: pending
# or: confirmed / not found
```

## How It Works

### Transactions

A transaction contains:

- sender and recipient addresses
- amount
- fee
- creation timestamp (nanoseconds)
- random 64-bit nonce
- signature

The node recovers the signer from the signature and verifies that it matches the
sender address. Hashes are domain-separated with the PixelPay chain ID. A
transaction is rejected if it is older than 24 hours, more than 10 minutes in
the future, or pays less than the 1 PXL minimum fee.

### Blocks and mining

- Transactions are ordered by fee in the pending block.
- The miner finds a nonce that satisfies the difficulty target.
- The coinbase pays `block reward + all transaction fees`.
- Rewards halve every 10,000 blocks, capping total mined supply at **970,000 PXL**.
- Empty blocks are limited to one every five seconds; user transactions bypass
  that interval.

### Mempool

| Rule | Value |
|---|---|
| Minimum fee | 1 PXL |
| Global pending limit | 1,000 transactions |
| Per-account pending limit | 100 transactions |
| Full-pool behavior | Evict the lowest-fee transaction if the new fee is higher |
| Expiry | Rejected at submission and pruned from the pool after 24 hours |

### Persistence and peers

- The chain and pending block are stored atomically in BoltDB and validated on
  load.
- Peers exchange accepted transactions and blocks.
- A node periodically adopts a longer valid chain.
- Equal-height forks are resolved by the lexicographically smaller tip hash.
- Blocks from peers are accepted even if their transactions are not in the local
  mempool; invalid pending transactions are pruned afterward.

## Desktop Wallet

A Wails desktop wallet lives in `cmd/wallet-gui`. It reuses the same Go wallet,
gRPC client, and signing code as the CLI.

### Build

Install the Wails CLI once:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```

Then build the app:

```bash
make build-gui
```

The output appears under `cmd/wallet-gui/build/bin` (on macOS:
`PixelPay Wallet.app`). Launch it from Finder or with:

```bash
open "cmd/wallet-gui/build/bin/PixelPay Wallet.app"
```

The GUI uses prebuilt frontend assets, so no npm install is required.

### Features

- Create a new wallet, or unlock an existing one
- Optional Argon2id + AES-256-GCM wallet encryption
- Copy address, view balance, available balance, and pending funds
- Send transactions with a configurable fee
- Check transaction status by hash
- Activity history for sent, received, mined, and pending transactions
- Import and export wallet backups
- Configure node address, TLS CA, and bearer token
- Lock the wallet without closing the app

### GUI data directory

The GUI keeps its wallet and settings separate from the CLI:

| OS | Path |
|---|---|
| macOS | `~/Library/Application Support/PixelPay/` |
| Linux | `~/.config/PixelPay/` |
| Windows | `%AppData%\PixelPay\` |

## CLI Reference

### Node

```bash
./pixelpay-node [flags]
```

| Flag | Default | Description |
|---|---|---|
| `-data` | `pixelpay-chain.db` | Path to the BoltDB chain file. Use `""` for in-memory state. |
| `-listen` | `127.0.0.1:3000` | gRPC listen address. |
| `-difficulty` | `20` | Proof-of-work difficulty for a new chain. |
| `-peer` | none | Peer node address. Repeat for multiple peers. |
| `-peer-interval` | `30s` | How often to sync with peers. |
| `-tls-cert` | none | TLS certificate path. |
| `-tls-key` | none | TLS private key path. |
| `-auth-token` | `PIXELPAY_AUTH_TOKEN` | Bearer token required from clients. |
| `-auth-token-file` | none | Read the bearer token from a `0600` file. |
| `-allow-insecure` | `false` | Allow non-loopback listening without TLS/auth. |

> [!WARNING]
> Listening on a non-loopback address requires TLS + token authentication unless
> `-allow-insecure` is explicitly set. Use `-allow-insecure` only on trusted
> networks.

### Wallet

```bash
./pixelpay-wallet [command] [flags]
```

| Flag | Description |
|---|---|
| `-address` | Print the wallet address. |
| `-balance` | Print the address, on-chain balance, available balance, and pending amount. |
| `-send` | Build, sign, and submit a transaction. |
| `-status <hash>` | Check whether a transaction is pending, confirmed, or unknown. |
| `-history` | Print confirmed and pending transaction history for the wallet. |
| `-limit` | Number of history entries to return (default `50`, max `200`). |
| `-offset` | History pagination offset (default `0`). |
| `-export <file>` | Back up `wallet.json` to a new file. |
| `-import <file>` | Import a wallet file. Refuses to overwrite an existing wallet. |
| `-receiver` | Recipient address for `-send`. |
| `-amount` | Amount to send. |
| `-fee` | Transaction fee (default `1`). |
| `-node` | Node gRPC address (default `localhost:3000`). |
| `-passphrase-file` | Read the wallet encryption passphrase from a `0600` file. |
| `-token` / `-token-file` | Bearer token or token file for a secured node. |
| `-tls-ca` | CA certificate for node TLS. |
| `-tls-server-name` | Override the TLS server name. |

Examples:

```bash
./pixelpay-wallet -address
./pixelpay-wallet -balance
./pixelpay-wallet -send -receiver <address> -amount 10 -fee 2
./pixelpay-wallet -status <tx-hash>
./pixelpay-wallet -history
./pixelpay-wallet -history -limit 20 -offset 20
./pixelpay-wallet -export wallet-backup.json
./pixelpay-wallet -import wallet-backup.json
```

### Miner

```bash
./pixelpay-miner -node localhost:3000 -address <wallet-address>
```

| Flag | Description |
|---|---|
| `-node` | Node address for solo mining. Required for solo mode. |
| `-address` | Wallet address that receives the coinbase reward. |
| `-pool` | Reserved for pool mining; not implemented yet. |
| `-token` / `-token-file` | Bearer token or token file for a secured node. |
| `-tls-ca` | CA certificate for node TLS. |
| `-tls-server-name` | Override the TLS server name. |

## Wallet Security

The wallet stores its key in `wallet.json` in the current directory. The file is
created with `0600` permissions, and the wallet refuses to leave an existing file
readable by other users.

### Encrypt the private key at rest

```bash
printf '%s' 'your passphrase' > wallet-passphrase
chmod 600 wallet-passphrase

./pixelpay-wallet -passphrase-file wallet-passphrase -balance
```

The private key is encrypted with **Argon2id** and **AES-256-GCM**. Existing
plaintext wallets are migrated automatically the first time they are loaded with
a passphrase. Without the passphrase an encrypted wallet cannot be opened.

> [!IMPORTANT]
> Never commit `wallet.json`, `wallet-passphrase`, or node token files.
> They are listed in `.gitignore`.

Back up and restore the wallet file:

```bash
./pixelpay-wallet -export wallet-backup.json
./pixelpay-wallet -import wallet-backup.json
```

Import refuses to overwrite an existing wallet. Keep the backup offline.

## Networking

### TLS and token authentication

Generate a local certificate and token:

```bash
printf '%s' 'secret' > node-token
chmod 600 node-token

openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout key.pem -out cert.pem -days 365 \
  -subj "/CN=localhost" \
  -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"
```

Start a secured node:

```bash
./pixelpay-node \
  -tls-cert cert.pem \
  -tls-key key.pem \
  -auth-token-file node-token
```

Connect with the wallet or miner:

```bash
./pixelpay-wallet -tls-ca cert.pem -token-file node-token -balance
./pixelpay-miner -node localhost:3000 -tls-ca cert.pem \
  -token-file node-token -address <wallet-address>
```

### Peer gossip

Run multiple nodes and connect them:

```bash
./pixelpay-node -data node1.db -listen 127.0.0.1:3001 \
  -peer 127.0.0.1:3002 -peer 127.0.0.1:3003

./pixelpay-node -data node2.db -listen 127.0.0.1:3002 \
  -peer 127.0.0.1:3001
```

Transactions and blocks are gossiped, and nodes periodically adopt a longer
valid chain. Peer connections are currently plaintext gRPC and are intended for
trusted networks.

### Rate limiting

The node limits requests per client IP (100 requests/second with a burst of 200)
and caps gRPC messages at 4 MiB. Large chains are downloaded as a stream of
individual blocks, so the chain size does not hit the message limit.

## Docker

```bash
docker build -t pixelpay-node .
docker run -v pixelpay-data:/data pixelpay-node
```

The image runs as an unprivileged user, stores the chain in the
`pixelpay-data` volume, and listens on loopback by default.

To expose the node securely:

```bash
docker run -p 3000:3000 \
  -v pixelpay-data:/data \
  -v "$PWD/certs:/certs" \
  -e PIXELPAY_AUTH_TOKEN=secret \
  pixelpay-node \
  -listen 0.0.0.0:3000 \
  -tls-cert /certs/cert.pem \
  -tls-key /certs/key.pem
```

`wallet.json` and local chain files are excluded from the Docker build context.

## gRPC API

The service is defined in [`api/api.proto`](api/api.proto).

| RPC | Type | Purpose |
|---|---|---|
| `GetAllBlocks` | server stream | Stream the chain block by block |
| `GetBlockByHash` | unary | Find a block by hash |
| `AddBlock` | unary | Submit a miner block; transactions must be in the local pool |
| `SubmitBlock` | unary | Submit a peer block; transactions may be new |
| `GetTxByHash` | unary | Find a confirmed transaction |
| `SendTx` | unary | Validate and submit a signed transaction |
| `GetBlockToMine` | unary | Fetch the pending block and total reward |
| `GetBalance` | unary | On-chain balance |
| `GetAccount` | unary | Atomic balance, pending, and available amounts |

## Configuration Defaults

| Setting | Value |
|---|---|
| Chain ID | `pixelpay-v1` |
| Default difficulty | `20` |
| Initial block reward | `50 PXL` |
| Reward halving interval | `10,000 blocks` |
| Total mined supply cap | `970,000 PXL` |
| Empty block interval | `5 seconds` |
| Minimum transaction fee | `1 PXL` |
| Transaction expiry | `24 hours` |
| Maximum future timestamp | `10 minutes` |
| Global mempool limit | `1,000 transactions` |
| Per-account mempool limit | `100 transactions` |
| Rate limit | `100 req/s`, burst `200` per IP |
| Maximum gRPC message | `4 MiB` |
| Default data file | `pixelpay-chain.db` |

## Project Layout

```text
.
├── api/                    Protobuf contract and generated gRPC stubs
├── cmd/
│   ├── node/               Node entrypoint and flags
│   ├── wallet/             Wallet CLI entrypoint
│   ├── wallet-gui/         Wails desktop wallet + frontend assets
│   └── miner/              Miner CLI entrypoint
├── internal/
│   ├── blockchain/         Hashing, Merkle roots, validation, proof of work
│   ├── client/             Shared gRPC dialing, TLS, and token handling
│   ├── config/             Consensus and economy constants
│   ├── miner/              Solo mining loop
│   ├── node/               gRPC server, BoltDB store, peers, auth, rate limits
│   ├── secret/             Secure 0600 secret-file reader
│   ├── wallet/             Key management, encryption, signing
│   └── walletclient/       Shared send/status/history client logic
├── Makefile
├── Dockerfile
└── README.md
```

## Development

Build the CLI tools into `bin/`:

```bash
make build
```

Build the desktop app:

```bash
make build-gui
```

Run the full verification suite:

```bash
make test
make race
make vet
make vuln
gofmt -l .
```

Tests cover block and transaction validation, signatures, proof of work, fees,
mempool eviction, persistence, TLS/token auth, rate limiting, wallet encryption,
concurrent wallet creation, peer sync, fork choice, and stream handling.

Regenerate protobuf stubs after changing [`api/api.proto`](api/api.proto):

```bash
protoc --go_out=. --go_opt=paths=source_relative \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative api/api.proto
```

## Security Model & Limitations

**What is protected:**

- Transactions are signed and verified with secp256k1 key recovery.
- Wallet keys are optionally encrypted at rest with Argon2id + AES-256-GCM.
- Wallet and secret files use `0600` permissions.
- The node defaults to loopback and refuses insecure public listening.
- TLS and bearer-token authentication are supported.
- Requests are rate-limited per IP and messages are size-capped.
- The chain is re-validated on load and peer blocks are fully checked.

**Current limitations:**

- Peer links are plaintext gRPC; use them only on trusted networks.
- Consensus is Nakamoto-style longest-chain selection with PoW, not Byzantine
  fault tolerance. Peers can censor or withhold blocks.
- Difficulty is fixed per chain; there is no automatic retargeting.
- Pool mining is not implemented (`-pool` returns an error).
- There is no light client, block explorer, or GUI wallet yet.
- Chain database versions are not backward compatible; remove old
  `pixelpay-chain.db` files when upgrading across state-format changes.

## Roadmap

- [x] gRPC node, wallet, and miner
- [x] Signed transactions and proof-of-work blocks
- [x] Durable BoltDB storage
- [x] Fee market and mempool priority
- [x] TLS, token auth, rate limiting, and secret files
- [x] Wallet encryption, backup/restore, and transaction status
- [x] Wails desktop wallet with transaction history
- [x] Peer gossip and fork choice
- [ ] Peer TLS/mTLS
- [ ] Pool mining
- [ ] Block explorer
- [ ] Dynamic difficulty retargeting

## Contributing

Contributions are welcome.

1. Fork the repository.
2. Create a focused branch.
3. Add or update tests.
4. Run `go test -race ./...` and `go vet ./...`.
5. Open a pull request with a clear description.

Please keep commits small and focused.

## License

No license file has been added to this repository yet. Add one before
redistributing or using the project commercially.

---

<div align="center">

Built with Go, gRPC, and a healthy respect for Merkle trees.

</div>
