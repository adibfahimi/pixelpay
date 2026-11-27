package main

import (
	"strings"
	"testing"
)

func TestSelectMode(t *testing.T) {
	tests := []struct {
		name string
		node string
		pool string
		mode string
		want string
	}{
		{name: "solo", node: "localhost:3000", mode: "solo"},
		{name: "no mode", want: "no mode selected"},
		{name: "both modes", node: "localhost:3000", pool: "localhost:9000", want: "choose either"},
		{name: "pool is not implemented", pool: "localhost:9000", want: "not implemented"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mode, err := selectMode(test.node, test.pool)

			if test.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if mode != test.mode {
					t.Fatalf("mode = %q, want %q", mode, test.mode)
				}
				return
			}

			if err == nil {
				t.Fatal("expected an error")
			}

			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error %q does not contain %q", err, test.want)
			}
		})
	}
}

func TestNormalizeNodeAddress(t *testing.T) {
	tests := map[string]string{
		"http://localhost:3000":  "localhost:3000",
		"https://localhost:3000": "localhost:3000",
		"localhost:3000":         "localhost:3000",
	}

	for input, want := range tests {
		if got := normalizeNodeAddress(input); got != want {
			t.Fatalf("normalizeNodeAddress(%q) = %q, want %q", input, got, want)
		}
	}
}
