package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	pixelpayclient "github.com/adibfahimi/pixelpay/internal/client"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/adibfahimi/pixelpay/internal/secret"
	"github.com/adibfahimi/pixelpay/internal/wallet"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// pendingOutgoing returns the total amount this address has sent in the
// pending block. The node currently exposes the pending pool through
// GetBlockToMine, so the wallet reuses it instead of maintaining a separate
// local copy that could drift.
func normalizeNodeAddress(address string) string {
	address = strings.TrimPrefix(address, "http://")
	address = strings.TrimPrefix(address, "https://")

	return address
}

func SendTransaction(ctx context.Context, client pb.BlockchainServiceClient, w wallet.Wallet, amount int64, fee int64, receiver string) (string, error) {
	if amount <= 0 {
		return "", fmt.Errorf("amount must be greater than zero")
	}

	if fee < config.MinTxFee {
		return "", fmt.Errorf("fee must be at least %d", config.MinTxFee)
	}

	if !blockchain.IsValidAddress(receiver) {
		return "", fmt.Errorf("invalid receiver address")
	}

	if amount+fee > w.Balance {
		return "", fmt.Errorf("you don't have enough balance (available: %d)", w.Balance)
	}

	tx := pb.Tx{
		FromAddress: w.Address,
		ToAddress:   receiver,
		Signature:   "",
		Hash:        "",
		Amount:      amount,
		Fee:         fee,
		Timestamp:   blockchain.NowTimestamp(),
		Nonce:       blockchain.NewNonce(),
	}

	tx.Hash = blockchain.CalculateTxHash(&tx)

	if err := w.SignTx(&tx); err != nil {
		return "", fmt.Errorf("an error occurred while signing tx: %w", err)
	}

	res, err := client.SendTx(ctx, &tx)
	if err != nil {
		return "", fmt.Errorf("an error occurred while sending tx: %w", err)
	}

	if res.Status != pb.TxResponse_PENDING {
		return "", fmt.Errorf("transaction failed: %s", res.TxHash)
	}

	return res.TxHash, nil
}

func transactionStatus(ctx context.Context, client pb.BlockchainServiceClient, hash string) (string, error) {
	if hash == "" {
		return "", fmt.Errorf("transaction hash is required")
	}

	_, err := client.GetTxByHash(ctx, &pb.HashRequest{Hash: hash})
	if err == nil {
		return "confirmed", nil
	}

	if status.Code(err) != codes.NotFound {
		return "", fmt.Errorf("an error occurred while checking transaction: %w", err)
	}

	res, err := client.GetBlockToMine(ctx, &pb.Empty{})
	if err != nil {
		if status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.NotFound {
			return "not found", nil
		}

		return "", fmt.Errorf("an error occurred while checking pending transactions: %w", err)
	}

	if res.Block != nil {
		for _, tx := range res.Block.Txs {
			if strings.EqualFold(tx.Hash, hash) {
				return "pending", nil
			}
		}
	}

	return "not found", nil
}

func main() {
	isSend := flag.Bool("send", false, "Send command")
	isBalance := flag.Bool("balance", false, "balance command")
	showAddress := flag.Bool("address", false, "Print the wallet address")
	exportPath := flag.String("export", "", "Export the wallet to a file")
	importPath := flag.String("import", "", "Import a wallet file")
	statusHash := flag.String("status", "", "Check transaction status by hash")
	receiver := flag.String("receiver", "", "Set receiver address")
	amount := flag.Int64("amount", 0, "Set amount to send")
	fee := flag.Int64("fee", config.MinTxFee, "Set transaction fee")
	nodeAddress := flag.String("node", "localhost:3000", "Set node address")
	token := flag.String("token", os.Getenv("PIXELPAY_AUTH_TOKEN"), "Bearer token for the node")
	tokenFile := flag.String("token-file", "", "Read the node auth token from a file")
	passphraseFile := flag.String("passphrase-file", "", "Read the wallet passphrase from a file")
	tlsCA := flag.String("tls-ca", "", "Path to the node TLS CA certificate")
	tlsServerName := flag.String("tls-server-name", "", "Override the TLS server name")

	flag.Parse()

	passphrase := os.Getenv("PIXELPAY_WALLET_PASSPHRASE")
	if *passphraseFile != "" {
		value, err := secret.ReadFile(*passphraseFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: failed to read passphrase file: %v\n", err)
			os.Exit(1)
		}

		passphrase = value
	}

	tokenValue := *token
	if *tokenFile != "" {
		value, err := secret.ReadFile(*tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: failed to read token file: %v\n", err)
			os.Exit(1)
		}

		tokenValue = value
	}

	address := normalizeNodeAddress(*nodeAddress)

	if *importPath != "" {
		if err := wallet.ImportWalletWithPassphrase(*importPath, passphrase); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("Wallet imported.")

		return
	}

	if *exportPath != "" || *showAddress {
		w := wallet.LoadWalletWithPassphrase(address, passphrase)

		if *exportPath != "" {
			if err := wallet.ExportWallet(*exportPath); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				os.Exit(1)
			}

			fmt.Printf("Wallet exported to %s\n", *exportPath)

			return
		}

		fmt.Println(w.Address)

		return
	}

	conn, err := pixelpayclient.Dial(address, pixelpayclient.Options{
		Token:         tokenValue,
		TLSCA:         *tlsCA,
		TLSServerName: *tlsServerName,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to configure client: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	client := pb.NewBlockchainServiceClient(conn)
	ctx := context.Background()

	if *statusHash != "" {
		status, err := transactionStatus(ctx, client, *statusHash)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Transaction %s: %s\n", *statusHash, status)

		return
	}

	w := wallet.LoadWalletWithPassphrase(address, passphrase)

	accountRes, err := client.GetAccount(ctx, &pb.AddressRequest{
		Address: w.Address,
	})

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	w.Balance = accountRes.Balance
	pending := accountRes.Pending
	available := accountRes.Available

	if *isBalance {
		fmt.Printf("Address: %s\n", w.Address)

		if pending > 0 {
			fmt.Printf("Your balance is: %d PXL (%d available, %d pending)\n", w.Balance, available, pending)
		} else {
			fmt.Printf("Your balance is: %d PXL\n", w.Balance)
		}
	} else if *isSend {
		sendWallet := w
		sendWallet.Balance = available

		txHash, err := SendTransaction(ctx, client, sendWallet, *amount, *fee, *receiver)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Transaction submitted to the mempool (pending): %s\n", txHash)
		fmt.Printf("Check confirmation with: pixelpay-wallet -status %s\n", txHash)
	} else {
		fmt.Println("Command not found :(")
	}
}
