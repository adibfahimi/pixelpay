package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestDialRejectsTokenWithoutTLS(t *testing.T) {
	if _, err := Dial("localhost:3000", Options{Token: "secret"}); err == nil {
		t.Fatal("expected token without TLS to be rejected")
	}
}

func TestDialRejectsInvalidCA(t *testing.T) {
	caFile := filepath.Join(t.TempDir(), "ca.pem")

	if err := os.WriteFile(caFile, []byte("not a certificate"), 0o644); err != nil {
		t.Fatalf("failed to write CA file: %v", err)
	}

	if _, err := Dial("localhost:3000", Options{TLSCA: caFile}); err == nil {
		t.Fatal("expected invalid CA to be rejected")
	}
}

func TestTokenInterceptorAddsMetadata(t *testing.T) {
	interceptor := tokenInterceptor("secret")

	invoker := func(ctx context.Context, method string, req, reply interface{}, conn *grpc.ClientConn, opts ...grpc.CallOption) error {
		md, ok := metadata.FromOutgoingContext(ctx)
		if !ok {
			t.Fatal("authorization metadata was not added")
		}

		values := md.Get("authorization")
		if len(values) != 1 || values[0] != "Bearer secret" {
			t.Fatalf("authorization = %v, want Bearer secret", values)
		}

		return nil
	}

	if err := interceptor(context.Background(), "/test/Method", nil, nil, nil, invoker); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
