package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/miner/mine"
	"github.com/adibfahimi/pixelpay/utils"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func normalizeNodeAddress(address string) string {
	address = strings.TrimPrefix(address, "http://")
	address = strings.TrimPrefix(address, "https://")

	return address
}

func selectMode(nodeAddress string, poolAddress string) (string, error) {
	if nodeAddress != "" && poolAddress != "" {
		return "", fmt.Errorf("choose either -node or -pool, not both")
	}

	if poolAddress != "" {
		return "", fmt.Errorf("pool mining is not implemented yet")
	}

	if nodeAddress == "" {
		return "", fmt.Errorf("no mode selected. For more information, use --help")
	}

	return "solo", nil
}

func main() {
	nodeAddress := flag.String("node", "", "set node address for solo mining")
	poolAddress := flag.String("pool", "", "set pool address for pool mining")
	address := flag.String("address", "", "set wallet address")

	flag.Parse()

	if *address == "" {
		fmt.Fprintln(os.Stderr, "error: no wallet address provided")
		os.Exit(1)
	}

	if !utils.IsValidAddress(*address) {
		fmt.Fprintln(os.Stderr, "error: invalid wallet address")
		os.Exit(1)
	}

	mode, err := selectMode(*nodeAddress, *poolAddress)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if mode != "solo" {
		fmt.Fprintf(os.Stderr, "error: unsupported mining mode %q\n", mode)
		os.Exit(1)
	}

	conn, err := grpc.NewClient(normalizeNodeAddress(*nodeAddress), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	client := pb.NewBlockchainServiceClient(conn)

	fmt.Println("start solo mining")
	mine.MineSolo(client, *address)
}
