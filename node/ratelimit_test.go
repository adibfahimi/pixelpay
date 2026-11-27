package main

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

func TestRateLimiterAllowsBurstThenRefills(t *testing.T) {
	limiter := newRateLimiter(1, 2)
	now := time.Unix(1000, 0)

	if !limiter.allowAt("client", now) {
		t.Fatal("first request should be allowed")
	}

	if !limiter.allowAt("client", now) {
		t.Fatal("second request should be allowed")
	}

	if limiter.allowAt("client", now) {
		t.Fatal("third request should be rate limited")
	}

	if !limiter.allowAt("client", now.Add(time.Second)) {
		t.Fatal("request should be allowed after refill")
	}
}

func TestRateLimiterSeparatesClients(t *testing.T) {
	limiter := newRateLimiter(1, 1)
	now := time.Unix(1000, 0)

	if !limiter.allowAt("a", now) {
		t.Fatal("client a should be allowed")
	}

	if !limiter.allowAt("b", now) {
		t.Fatal("client b should have its own bucket")
	}

	if limiter.allowAt("a", now) {
		t.Fatal("client a should be rate limited")
	}
}

func TestRateLimiterCleansUpStaleBuckets(t *testing.T) {
	limiter := newRateLimiter(1, 1)
	now := time.Unix(1000, 0)

	limiter.allowAt("a", now)
	limiter.allowAt("b", now)

	limiter.allowAt("c", now.Add(10*time.Minute))

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	if len(limiter.buckets) != 1 {
		t.Fatalf("expected stale buckets to be removed, got %d", len(limiter.buckets))
	}
}

func TestRateLimiterInterceptor(t *testing.T) {
	limiter := newRateLimiter(1, 1)
	ctx := peer.NewContext(context.Background(), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 5000},
	})

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	if _, err := limiter.unaryInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler); err != nil {
		t.Fatalf("first request failed: %v", err)
	}

	_, err := limiter.unaryInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler)
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted, got: %v", err)
	}
}
