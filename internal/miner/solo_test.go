package miner

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestIsRetryable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"failed precondition", status.Error(codes.FailedPrecondition, "wait"), true},
		{"aborted", status.Error(codes.Aborted, "stale"), true},
		{"internal", status.Error(codes.Internal, "boom"), false},
		{"unavailable", status.Error(codes.Unavailable, "offline"), false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isRetryable(test.err); got != test.want {
				t.Fatalf("isRetryable(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}
