package main

import (
	"flag"
	"fmt"
	"log"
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

func main() {
	nodeAddress := flag.String("node", "", "set node address for solo mining")
	poolAddress := flag.String("pool", "", "set pool address for pool mining")
	address := flag.String("address", "", "set wallet address")

	flag.Parse()

	if *address == "" {
		fmt.Println("no wallet address provided")
		return
	}

	if !utils.IsValidAddress(*address) {
		fmt.Println("invalid wallet address")
		return
	}

	if *nodeAddress == "" && *poolAddress == "" {
		fmt.Println("no mode selected. For more information, use --help")
		return
	}

	addressToConnect := "localhost:3000"
	if *nodeAddress != "" {
		addressToConnect = normalizeNodeAddress(*nodeAddress)
	}

	conn, err := grpc.NewClient(addressToConnect, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	client := pb.NewBlockchainServiceClient(conn)

	if *nodeAddress != "" {
		fmt.Println("start solo mining")
		mine.MineSolo(client, *address)
	} else {
		fmt.Println("start pool mining")
		// mine.MinePool(*poolAddress, *address)
	}
}
