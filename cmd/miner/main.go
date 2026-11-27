package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	pixelpayclient "github.com/adibfahimi/pixelpay/internal/client"
	"github.com/adibfahimi/pixelpay/internal/miner"
	"github.com/adibfahimi/pixelpay/internal/secret"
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
	token := flag.String("token", os.Getenv("PIXELPAY_AUTH_TOKEN"), "bearer token for the node")
	tokenFile := flag.String("token-file", "", "read the node auth token from a file")
	tlsCA := flag.String("tls-ca", "", "path to the node TLS CA certificate")
	tlsServerName := flag.String("tls-server-name", "", "override the TLS server name")

	flag.Parse()

	if *address == "" {
		fmt.Fprintln(os.Stderr, "error: no wallet address provided")
		os.Exit(1)
	}

	if !blockchain.IsValidAddress(*address) {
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

	tokenValue := *token
	if *tokenFile != "" {
		value, err := secret.ReadFile(*tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: failed to read token file: %v\n", err)
			os.Exit(1)
		}

		tokenValue = value
	}

	conn, err := pixelpayclient.Dial(normalizeNodeAddress(*nodeAddress), pixelpayclient.Options{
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

	fmt.Println("start solo mining")
	miner.MineSolo(client, *address)
}
