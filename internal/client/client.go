package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

type Options struct {
	Token         string
	TLSCA         string
	TLSServerName string
}

func validateOptions(options Options) error {
	if options.Token != "" && options.TLSCA == "" {
		return fmt.Errorf("an auth token requires -tls-ca so the token is not sent in plaintext")
	}

	return nil
}

func Dial(address string, options Options) (*grpc.ClientConn, error) {
	if err := validateOptions(options); err != nil {
		return nil, err
	}

	dialOptions := make([]grpc.DialOption, 0, 2)

	if options.TLSCA == "" {
		dialOptions = append(dialOptions, grpc.WithTransportCredentials(insecure.NewCredentials()))
	} else {
		certificate, err := os.ReadFile(options.TLSCA)
		if err != nil {
			return nil, fmt.Errorf("read TLS CA file: %w", err)
		}

		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(certificate) {
			return nil, fmt.Errorf("TLS CA file %s does not contain a valid certificate", options.TLSCA)
		}

		tlsConfig := &tls.Config{
			RootCAs:    pool,
			ServerName: options.TLSServerName,
			MinVersion: tls.VersionTLS12,
		}

		dialOptions = append(dialOptions, grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	}

	if options.Token != "" {
		dialOptions = append(dialOptions, grpc.WithUnaryInterceptor(tokenInterceptor(options.Token)))
	}

	return grpc.NewClient(address, dialOptions...)
}

func tokenInterceptor(token string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply interface{}, conn *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)

		return invoker(ctx, method, req, reply, conn, opts...)
	}
}
