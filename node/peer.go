package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	peerclient "github.com/adibfahimi/pixelpay/internal/client"
)

func (s *server) syncFromPeer(address string) error {
	conn, err := peerclient.Dial(address, peerclient.Options{})
	if err != nil {
		return fmt.Errorf("dial peer: %w", err)
	}
	defer conn.Close()

	client := pb.NewBlockchainServiceClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stream, err := client.GetAllBlocks(ctx, &pb.Empty{})
	if err != nil {
		return fmt.Errorf("get peer blocks: %w", err)
	}

	var chain []*pb.Block

	for {
		block, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("receive peer block: %w", err)
		}

		chain = append(chain, block)
	}

	if len(chain) == 0 {
		return nil
	}

	s.mu.Lock()
	adopted, err := s.adoptChainLocked(chain, chain[0].Difficulty)
	s.mu.Unlock()

	if err != nil {
		return fmt.Errorf("adopt peer chain: %w", err)
	}

	if adopted {
		log.Printf("adopted chain from peer %s (height %d)", address, len(chain))
	}

	return nil
}

func (s *server) syncLoop(address string, interval time.Duration) {
	if address == "" {
		return
	}

	for {
		if err := s.syncFromPeer(address); err != nil {
			log.Printf("peer sync failed: %v", err)
		}

		if interval <= 0 {
			return
		}

		time.Sleep(interval)
	}
}
