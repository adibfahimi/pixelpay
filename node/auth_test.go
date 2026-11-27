package main

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestTokenAuthInterceptor(t *testing.T) {
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	tests := []struct {
		name   string
		token  string
		values []string
		code   codes.Code
	}{
		{name: "disabled", token: "", code: codes.OK},
		{name: "valid", token: "secret", values: []string{"Bearer secret"}, code: codes.OK},
		{name: "missing", token: "secret", code: codes.Unauthenticated},
		{name: "wrong", token: "secret", values: []string{"Bearer wrong"}, code: codes.Unauthenticated},
		{name: "wrong scheme", token: "secret", values: []string{"Basic secret"}, code: codes.Unauthenticated},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()

			if test.values != nil {
				ctx = metadata.NewIncomingContext(ctx, metadata.MD{authorizationHeader: test.values})
			}

			_, err := tokenAuthInterceptor(test.token)(ctx, nil, &grpc.UnaryServerInfo{}, handler)
			if status.Code(err) != test.code {
				t.Fatalf("status = %v, want %v (err: %v)", status.Code(err), test.code, err)
			}
		})
	}
}
