package main

import (
	"flag"
	"log"
	"os"
	"strings"
	"time"

	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/adibfahimi/pixelpay/internal/node"
	"github.com/adibfahimi/pixelpay/internal/secret"
)

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(value string) error {
	*s = append(*s, value)

	return nil
}

func main() {
	chainFile := flag.String("data", "pixelpay-chain.db", "path to the chain database file")
	listenAddress := flag.String("listen", "127.0.0.1:3000", "address to listen on")
	allowInsecure := flag.Bool("allow-insecure", false, "allow non-loopback listening without authentication")
	difficulty := flag.Int64("difficulty", config.DefaultDifficulty, "proof of work difficulty")
	peerInterval := flag.Duration("peer-interval", 30*time.Second, "peer sync interval")
	tlsCert := flag.String("tls-cert", "", "path to the TLS certificate")
	tlsKey := flag.String("tls-key", "", "path to the TLS private key")
	authToken := flag.String("auth-token", os.Getenv("PIXELPAY_AUTH_TOKEN"), "bearer token required from clients")
	authTokenFile := flag.String("auth-token-file", "", "read the bearer token from a file")

	var peers stringList
	flag.Var(&peers, "peer", "peer node to sync and gossip with (repeatable)")

	flag.Parse()

	if *authTokenFile != "" {
		value, err := secret.ReadFile(*authTokenFile)
		if err != nil {
			log.Fatalf("failed to read auth token file: %v", err)
		}

		*authToken = value
	}

	if err := node.Run(node.Options{
		ChainFile:     *chainFile,
		ListenAddress: *listenAddress,
		Difficulty:    *difficulty,
		Peers:         peers,
		PeerInterval:  *peerInterval,
		TLSCert:       *tlsCert,
		TLSKey:        *tlsKey,
		AuthToken:     *authToken,
		AllowInsecure: *allowInsecure,
	}); err != nil {
		log.Fatalf("node stopped: %v", err)
	}
}
