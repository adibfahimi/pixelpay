package node

import (
	"fmt"
	"log"
	"net"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/config"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// Options configures a node process.
type Options struct {
	ChainFile     string
	ListenAddress string
	Difficulty    int64
	Peers         []string
	PeerInterval  time.Duration
	TLSCert       string
	TLSKey        string
	AuthToken     string
	AllowInsecure bool
}

// Run starts the node and blocks until the gRPC server stops.
func Run(options Options) error {
	tlsConfigured := options.TLSCert != "" || options.TLSKey != ""

	if (options.TLSCert == "") != (options.TLSKey == "") {
		return fmt.Errorf("both -tls-cert and -tls-key are required to enable TLS")
	}

	if options.AuthToken != "" && !tlsConfigured {
		return fmt.Errorf("auth token requires TLS; set -tls-cert and -tls-key")
	}

	if err := validateListenAddress(options.ListenAddress, tlsConfigured, options.AuthToken, options.AllowInsecure); err != nil {
		return err
	}

	if options.AllowInsecure && !tlsConfigured && options.AuthToken == "" {
		log.Printf("WARNING: listening on %s without TLS or authentication", options.ListenAddress)
	}

	s, err := newServerWithDifficulty(options.ChainFile, options.Difficulty)
	if err != nil {
		return fmt.Errorf("load chain: %w", err)
	}
	defer s.Close()

	s.peers = options.Peers

	for _, peer := range options.Peers {
		log.Printf("syncing and gossiping with peer %s every %s", peer, options.PeerInterval)
		go s.syncLoop(peer, options.PeerInterval)
	}

	listener, err := net.Listen("tcp", options.ListenAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	limiter := newRateLimiter(config.RateLimitPerSecond, config.RateLimitBurst)

	serverOptions := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(config.MaxGRPCMessageSize),
		grpc.MaxSendMsgSize(config.MaxGRPCMessageSize),
		grpc.MaxConcurrentStreams(100),
		grpc.ChainUnaryInterceptor(
			limiter.unaryInterceptor,
			tokenAuthInterceptor(options.AuthToken),
		),
	}

	if tlsConfigured {
		transportCredentials, err := credentials.NewServerTLSFromFile(options.TLSCert, options.TLSKey)
		if err != nil {
			return fmt.Errorf("configure TLS: %w", err)
		}

		serverOptions = append(serverOptions, grpc.Creds(transportCredentials))
	}

	grpcServer := grpc.NewServer(serverOptions...)

	pb.RegisterBlockchainServiceServer(grpcServer, s)

	log.Printf("server listening at %v (height %d, difficulty %d, reward %d, tls %v, auth %v)",
		listener.Addr(), len(s.chain), s.difficulty, s.miningReward, tlsConfigured, options.AuthToken != "")

	return grpcServer.Serve(listener)
}
