package main

import (
	"context"
	"strings"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/utils"
	"github.com/adibfahimi/pixelpay/wallet/wallet"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeClient struct {
	pb.BlockchainServiceClient

	response *pb.TxResponse
	err      error
	sent     *pb.Tx
}

func (f *fakeClient) SendTx(ctx context.Context, tx *pb.Tx, opts ...grpc.CallOption) (*pb.TxResponse, error) {
	f.sent = tx
	return f.response, f.err
}

func testWallet(t *testing.T) (wallet.Wallet, string) {
	t.Helper()

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	address := crypto.PubkeyToAddress(key.PublicKey).Hex()

	return wallet.Wallet{
		PrivateKey: hexutil.Encode(crypto.FromECDSA(key)),
		Address:    address,
		Balance:    50,
	}, address
}

func TestSendTransactionSuccess(t *testing.T) {
	w, _ := testWallet(t)
	_, recipient := testWallet(t)

	client := &fakeClient{
		response: &pb.TxResponse{
			TxHash: "0xabc",
			Status: pb.TxResponse_PENDING,
		},
	}

	txHash, err := SendTransaction(context.Background(), client, w, 10, recipient)
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}

	if txHash != "0xabc" {
		t.Fatalf("tx hash = %s, want 0xabc", txHash)
	}

	if client.sent == nil {
		t.Fatal("transaction was not sent")
	}

	if err := utils.IsValidTx(client.sent); err != nil {
		t.Fatalf("sent transaction is invalid: %v", err)
	}

	if client.sent.Amount != 10 {
		t.Fatalf("amount = %d, want 10", client.sent.Amount)
	}
}

func TestSendTransactionReturnsNodeErrors(t *testing.T) {
	w, _ := testWallet(t)
	_, recipient := testWallet(t)

	tests := []struct {
		name   string
		err    error
		status pb.TxResponse_Status
		want   string
	}{
		{
			name: "already pending",
			err:  status.Error(codes.AlreadyExists, "transaction is already pending"),
			want: "already pending",
		},
		{
			name: "insufficient balance",
			err:  status.Error(codes.FailedPrecondition, "insufficient balance"),
			want: "insufficient balance",
		},
		{
			name:   "failed status",
			status: pb.TxResponse_FAILED,
			want:   "transaction failed",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &fakeClient{
				response: &pb.TxResponse{TxHash: "0xfailed", Status: test.status},
				err:      test.err,
			}

			_, err := SendTransaction(context.Background(), client, w, 10, recipient)
			if err == nil {
				t.Fatal("expected an error")
			}

			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error %q does not contain %q", err, test.want)
			}
		})
	}
}

func TestSendTransactionValidatesInput(t *testing.T) {
	w, _ := testWallet(t)
	_, recipient := testWallet(t)

	if _, err := SendTransaction(context.Background(), &fakeClient{}, w, 0, recipient); err == nil {
		t.Fatal("expected zero amount to be rejected")
	}

	if _, err := SendTransaction(context.Background(), &fakeClient{}, w, -1, recipient); err == nil {
		t.Fatal("expected negative amount to be rejected")
	}

	if _, err := SendTransaction(context.Background(), &fakeClient{}, w, 10, "0x123"); err == nil {
		t.Fatal("expected invalid receiver to be rejected")
	}

	client := &fakeClient{}
	if _, err := SendTransaction(context.Background(), client, w, w.Balance+1, recipient); err == nil {
		t.Fatal("expected insufficient balance to be rejected")
	}

	if client.sent != nil {
		t.Fatal("invalid transaction was sent to the node")
	}
}
