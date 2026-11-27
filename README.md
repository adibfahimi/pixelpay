# Pixelpay

Pixelpay is a simple blockchain project built with gRPC.

## Project Components

The project consists of three main components:

1. Node
2. Wallet
3. Miner

## Building the Project

To build the project components, use the following commands:

```bash
go build -o pixelpay-node ./node
go build -o pixelpay-wallet ./wallet
go build -o pixelpay-miner ./miner
```

## Running with Docker

Alternatively, you can run the node using Docker:

```bash
git clone https://github.com/adibfahimi/pixelpay
cd pixelpay
docker build -t pixelpay-node .
docker run -v pixelpay-data:/data pixelpay-node
```

The container runs as an unprivileged user, stores the chain in the
`pixelpay-data` volume, and listens only on loopback by default. To expose it,
configure TLS and a token:

```bash
docker run -p 3000:3000 -v pixelpay-data:/data \
  -v "$PWD/certs:/certs" -e PIXELPAY_AUTH_TOKEN=secret \
  pixelpay-node -listen 0.0.0.0:3000 \
  -tls-cert /certs/cert.pem -tls-key /certs/key.pem
```

Exposing the node without TLS and authentication requires the explicit
`-allow-insecure` flag. `wallet.json` and local chain files are excluded from
the build context.

## Chain data

The node persists the chain and pending transactions in a BoltDB database
called `pixelpay-chain.db` by default, and reloads it on startup. Use `-data`
to choose another path:

```bash
./pixelpay-node -data /var/lib/pixelpay/chain.db
```

Pass `-data ""` to run with in-memory state only. Chain files from older
versions are not compatible; remove the old file when upgrading.

## Peer sync and gossip

A node can connect to one or more peers. Transactions and blocks are gossiped,
and nodes periodically adopt a longer valid chain. Equal-height forks are
resolved deterministically by the lexicographically smaller tip hash:

```bash
./pixelpay-node -data node1.db -listen 127.0.0.1:3001 \
  -peer 127.0.0.1:3002 -peer 127.0.0.1:3003 -peer-interval 30s
```

Peer connections currently use plaintext gRPC and are intended for trusted
networks. This is Nakamoto-style longest-chain selection, not a full Byzantine
consensus protocol; peers can censor or withhold blocks.

## Network security

The node listens on `127.0.0.1:3000` by default. Listening on a non-loopback
address requires token authentication with TLS, unless `-allow-insecure` is
passed explicitly:

```bash
./pixelpay-node -listen 0.0.0.0:3000 -allow-insecure
```

TLS and token authentication are optional. A token is only accepted when TLS is
enabled, so credentials are never sent in plaintext. Prefer secret files over
command-line or environment values:

```bash
printf '%s' 'secret' > node-token
chmod 600 node-token

openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout key.pem -out cert.pem -days 365 -subj "/CN=localhost"

./pixelpay-node -tls-cert cert.pem -tls-key key.pem -auth-token-file node-token

./pixelpay-wallet -tls-ca cert.pem -token-file node-token -balance
./pixelpay-miner -node localhost:3000 -tls-ca cert.pem -token-file node-token \
  -address <wallet-address>
```

`PIXELPAY_AUTH_TOKEN` and `-token` are still available for automation, but files
keep secrets out of shell history and process arguments. The node also rate
limits requests per client IP and rejects oversized gRPC messages.

## Using the Wallet and Miner

After setting up the node, you can use the wallet or miner. Use the following
commands to see available options:

```bash
./pixelpay-wallet -help
./pixelpay-miner -help
```

Start the node first, then create a wallet and read its address:

```bash
./pixelpay-wallet -address
```

`-balance` also prints the address before the balance. Back up and restore the
wallet file with:

```bash
./pixelpay-wallet -export wallet-backup.json
./pixelpay-wallet -import wallet-backup.json
```

Import refuses to overwrite an existing wallet. Mine to the printed address with
the node running:

```bash
./pixelpay-miner -node localhost:3000 -address <wallet-address>
```

Send a transaction to another address. The default fee is 1 PXL; higher fees
are prioritized by miners:

```bash
./pixelpay-wallet -send -receiver <receiver-address> -amount 10 -fee 1
```

## Wallet security

The wallet stores its private key in `wallet.json` in the current directory.
The file is created with `0600` permissions, and the wallet refuses to leave an
existing file readable by other users. Never commit `wallet.json`; it is listed
in `.gitignore`.

To encrypt the private key at rest, provide a passphrase file:

```bash
printf '%s' 'your passphrase' > wallet-passphrase
chmod 600 wallet-passphrase
./pixelpay-wallet -passphrase-file wallet-passphrase -balance
```

The key is encrypted with Argon2id and AES-256-GCM. Existing plaintext wallets
are migrated automatically the next time they are loaded with a passphrase.
Without the passphrase an encrypted wallet cannot be opened.
`PIXELPAY_WALLET_PASSPHRASE` is still available for automation, but a 0600 file
keeps the passphrase out of shell history and process arguments.

## Notes

- The first block may contain only the coinbase reward so that a miner can
  bootstrap its balance. After that, empty blocks are rate limited to one every
  five seconds, while blocks that contain transactions are produced immediately.
- Transaction signatures are verified by the node using Ethereum-style
  secp256k1 key recovery.
- Transactions include a random nonce, are domain-separated with a chain ID, and
  expire after 24 hours.
- Every transaction pays a fee. Miners order the mempool by fee, collect fees in
  the coinbase, and evict the lowest-fee transaction when the pool is full.
- Block difficulty is fixed by the node and every block's proof of work is
  checked before it is accepted.
