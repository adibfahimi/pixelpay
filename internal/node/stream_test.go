package node

import (
	"fmt"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	"google.golang.org/grpc"
)

type fakeBlockStream struct {
	grpc.ServerStream

	blocks []*pb.Block
	err    error
}

func (f *fakeBlockStream) Send(block *pb.Block) error {
	if f.err != nil {
		return f.err
	}

	f.blocks = append(f.blocks, block)

	return nil
}

func TestGetAllBlocksStreamsLargeChain(t *testing.T) {
	s := newTestServer(t)

	s.mu.Lock()
	for i := 0; i < 6000; i++ {
		s.chain = append(s.chain, &pb.Block{Hash: fmt.Sprintf("0x%064x", i)})
	}
	expected := len(s.chain)
	s.mu.Unlock()

	stream := &fakeBlockStream{}
	if err := s.GetAllBlocks(&pb.Empty{}, stream); err != nil {
		t.Fatalf("failed to stream blocks: %v", err)
	}

	if len(stream.blocks) != expected {
		t.Fatalf("streamed %d blocks, want %d", len(stream.blocks), expected)
	}
}

func TestGetAllBlocksPropagatesStreamErrors(t *testing.T) {
	s := newTestServer(t)
	stream := &fakeBlockStream{err: fmt.Errorf("connection closed")}

	if err := s.GetAllBlocks(&pb.Empty{}, stream); err == nil {
		t.Fatal("expected stream error to be returned")
	}
}
