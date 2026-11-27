package main

import (
	"fmt"
	"net"
	"strings"
)

func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}

	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}

	return ip.IsLoopback()
}

func validateListenAddress(address string, tlsConfigured bool, authToken string, allowInsecure bool) error {
	if allowInsecure {
		return nil
	}

	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", address, err)
	}

	if isLoopbackHost(host) {
		return nil
	}

	if authToken == "" {
		return fmt.Errorf("refusing to listen on %s without token authentication; set -auth-token (TLS is required) or -allow-insecure", address)
	}

	if !tlsConfigured {
		return fmt.Errorf("auth token requires TLS; set -tls-cert and -tls-key")
	}

	return nil
}
