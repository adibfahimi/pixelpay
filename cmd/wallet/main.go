package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	pixelpayclient "github.com/adibfahimi/pixelpay/internal/client"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/adibfahimi/pixelpay/internal/secret"
	"github.com/adibfahimi/pixelpay/internal/wallet"
	"github.com/adibfahimi/pixelpay/internal/walletclient"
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

func printHistory(response *pb.AccountTxResponse) {
	if len(response.Transactions) == 0 {
		fmt.Println("No transactions found.")
		return
	}

	writer := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "TYPE\tAMOUNT\tFEE\tCOUNTERPARTY\tSTATUS\tTIME\tHASH")

	for _, tx := range response.Transactions {
		counterparty := tx.ToAddress

		switch tx.Direction {
		case "received":
			counterparty = tx.FromAddress
		case "mined":
			counterparty = "mining reward"
		case "self":
			counterparty = "self"
		}

		status := "confirmed"
		if tx.Pending {
			status = "pending"
		} else if tx.BlockHeight > 0 {
			status = fmt.Sprintf("confirmed (block %d)", tx.BlockHeight)
		}

		when := time.Unix(0, tx.Timestamp).Format("2006-01-02 15:04:05")
		fmt.Fprintf(writer, "%s\t%d\t%d\t%s\t%s\t%s\t%s\n",
			tx.Direction, tx.Amount, tx.Fee, counterparty, status, when, tx.Hash)
	}

	writer.Flush()
	fmt.Printf("\n%d transaction(s)\n", response.Total)
}

func main() {
	isSend := flag.Bool("send", false, "Send command")
	isBalance := flag.Bool("balance", false, "balance command")
	history := flag.Bool("history", false, "Show transaction history")
	showAddress := flag.Bool("address", false, "Print the wallet address")
	exportPath := flag.String("export", "", "Export the wallet to a file")
	importPath := flag.String("import", "", "Import a wallet file")
	statusHash := flag.String("status", "", "Check transaction status by hash")
	limit := flag.Int("limit", 50, "History result limit")
	offset := flag.Int("offset", 0, "History result offset")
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
		status, err := walletclient.Status(ctx, client, *statusHash)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Transaction %s: %s\n", *statusHash, status)

		return
	}

	w := wallet.LoadWalletWithPassphrase(address, passphrase)

	if *history {
		response, err := walletclient.History(ctx, client, w.Address, int32(*limit), int32(*offset))
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		printHistory(response)

		return
	}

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

		txHash, err := walletclient.Send(ctx, client, sendWallet, *amount, *fee, *receiver)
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
