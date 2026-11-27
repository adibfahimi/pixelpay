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
docker run -p 3000:3000 -v pixelpay-data:/data pixelpay-node
```

The container runs as an unprivileged user and stores the chain in the
`pixelpay-data` volume. `wallet.json` and local chain files are excluded from
the build context.

## Chain data

The node persists the chain and pending transactions in
`pixelpay-chain.json` by default, and reloads it on startup. Use `-data` to
choose another path:

```bash
./pixelpay-node -data /var/lib/pixelpay/chain.json
```

Pass `-data ""` to run with in-memory state only.

## Using the Wallet and Miner

After setting up the node, you can use the wallet or miner. Use the following
commands to see available options:

```bash
./pixelpay-wallet -help
./pixelpay-miner -help
```

Start the node first, then create a wallet and read its address:

```bash
./pixelpay-wallet -balance
```

Mine to that address with the node running:

```bash
./pixelpay-miner -node localhost:3000 -address <wallet-address>
```

Send a transaction to another address:

```bash
./pixelpay-wallet -send -receiver <receiver-address> -amount 10
```

## Wallet security

The wallet stores its private key in `wallet.json` in the current directory.
The file is created with `0600` permissions, and the wallet refuses to leave an
existing file readable by other users. Never commit `wallet.json`; it is listed
in `.gitignore`.

## Notes

- The first block may contain only the coinbase reward so that a miner can
  bootstrap its balance. Later blocks require pending transactions.
- Transaction signatures are verified by the node using Ethereum-style
  secp256k1 key recovery.
- Block difficulty is fixed by the node and every block's proof of work is
  checked before it is accepted.
