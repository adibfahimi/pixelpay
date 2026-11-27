package main

import "testing"

func TestValidateListenAddress(t *testing.T) {
	tests := []struct {
		name          string
		address       string
		tlsConfigured bool
		authToken     string
		allowInsecure bool
		wantError     bool
	}{
		{name: "ipv4 loopback", address: "127.0.0.1:3000"},
		{name: "ipv6 loopback", address: "[::1]:3000"},
		{name: "localhost", address: "localhost:3000"},
		{name: "all interfaces", address: ":3000", wantError: true},
		{name: "ipv4 wildcard", address: "0.0.0.0:3000", wantError: true},
		{name: "lan address", address: "192.168.1.10:3000", wantError: true},
		{name: "wildcard with token and tls", address: "0.0.0.0:3000", tlsConfigured: true, authToken: "secret"},
		{name: "wildcard with token but no tls", address: "0.0.0.0:3000", authToken: "secret", wantError: true},
		{name: "wildcard explicitly insecure", address: "0.0.0.0:3000", allowInsecure: true},
		{name: "invalid address", address: "not-an-address", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateListenAddress(test.address, test.tlsConfigured, test.authToken, test.allowInsecure)
			if test.wantError && err == nil {
				t.Fatal("expected an error")
			}
			if !test.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
