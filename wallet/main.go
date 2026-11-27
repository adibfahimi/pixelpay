package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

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

func SendTransaction(ctx context.Context, client pb.BlockchainServiceClient, w wallet.Wallet, amount int64, receiver string) {
	if amount <= 0 {
		fmt.Println("amount must be greater than zero")
		return
	}

	if !utils.IsValidAddress(receiver) {
		fmt.Println("invalid receiver address")
		return
	}

	if amount > w.Balance {
		fmt.Println("you don't have enough balance")
		return
	}

	tx := pb.Tx{
		FromAddress: w.Address,
		ToAddress:   receiver,
		Signature:   "",
		Hash:        "",
		Amount:      amount,
		Timestamp:   time.Now().Unix(),
	}

	tx.Hash = utils.CalculateTxHash(&tx)

	if err := w.SignTx(&tx); err != nil {
		log.Fatalf("an error occured while signing tx: %v", err)
	}

	res, err := client.SendTx(ctx, &tx)
	if err != nil {
		log.Fatalf("an error occured while sending tx: %v", err)
	}

	if res.Status == pb.TxResponse_PENDING {
		fmt.Printf("Transaction sent successfully! tx hash: %s\n", res.TxHash)
	} else {
		fmt.Printf("Transaction failed! tx hash: %s\n", res.TxHash)
	}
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
		log.Fatalf("an error occured while getting balance: %v", err)
	}

	w.Balance = balanceRes.Balance

	if *isBalance {
		fmt.Printf("Your balance is: %d PXL\n", w.Balance)
	} else if *isSend {
		SendTransaction(ctx, client, w, *amount, *receiver)
	} else {
		fmt.Println("Command not found :(")
	}
}
