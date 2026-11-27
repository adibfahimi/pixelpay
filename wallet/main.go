package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/utils"
	"github.com/adibfahimi/pixelpay/wallet/wallet"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func normalizeNodeAddress(address string) string {
	address = strings.TrimPrefix(address, "http://")
	address = strings.TrimPrefix(address, "https://")

	return address
}

func SendTransaction(ctx context.Context, client pb.BlockchainServiceClient, w wallet.Wallet, amount int64, receiver string) (string, error) {
	if amount <= 0 {
		return "", fmt.Errorf("amount must be greater than zero")
	}

	if !utils.IsValidAddress(receiver) {
		return "", fmt.Errorf("invalid receiver address")
	}

	if amount > w.Balance {
		return "", fmt.Errorf("you don't have enough balance")
	}

	tx := pb.Tx{
		FromAddress: w.Address,
		ToAddress:   receiver,
		Signature:   "",
		Hash:        "",
		Amount:      amount,
		Timestamp:   utils.NowTimestamp(),
	}

	tx.Hash = utils.CalculateTxHash(&tx)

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

func main() {
	isSend := flag.Bool("send", false, "Send command")
	isBalance := flag.Bool("balance", false, "balance command")
	receiver := flag.String("receiver", "", "Set receiver address")
	amount := flag.Int64("amount", 0, "Set amount to send")
	nodeAddress := flag.String("node", "localhost:3000", "Set node address")

	flag.Parse()

	address := normalizeNodeAddress(*nodeAddress)
	w := wallet.LoadWallet(address)

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	client := pb.NewBlockchainServiceClient(conn)
	ctx := context.Background()

	balanceRes, err := client.GetBalance(ctx, &pb.AddressRequest{
		Address: w.Address,
	})

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	w.Balance = balanceRes.Balance

	if *isBalance {
		fmt.Printf("Your balance is: %d PXL\n", w.Balance)
	} else if *isSend {
		txHash, err := SendTransaction(ctx, client, w, *amount, *receiver)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Transaction sent successfully! tx hash: %s\n", txHash)
	} else {
		fmt.Println("Command not found :(")
	}
}
