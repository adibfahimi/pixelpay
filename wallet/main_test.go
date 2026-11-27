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

	pendingBlock *pb.Block
	pendingErr   error

	confirmed *pb.Tx
	txErr     error
}

func (f *fakeClient) SendTx(ctx context.Context, tx *pb.Tx, opts ...grpc.CallOption) (*pb.TxResponse, error) {
	f.sent = tx
	return f.response, f.err
}

func (f *fakeClient) GetTxByHash(ctx context.Context, in *pb.HashRequest, opts ...grpc.CallOption) (*pb.Tx, error) {
	if f.txErr != nil {
		return nil, f.txErr
	}

	return f.confirmed, nil
}

func (f *fakeClient) GetBlockToMine(ctx context.Context, in *pb.Empty, opts ...grpc.CallOption) (*pb.BlockToMineResponse, error) {
	if f.pendingErr != nil {
		return nil, f.pendingErr
	}

	return &pb.BlockToMineResponse{Block: f.pendingBlock}, nil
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

func TestPendingOutgoing(t *testing.T) {
	w, address := testWallet(t)
	_, other := testWallet(t)
	_, third := testWallet(t)

	block := &pb.Block{
		Txs: []*pb.Tx{
			{FromAddress: address, ToAddress: other, Amount: 10},
			{FromAddress: strings.ToLower(address), ToAddress: third, Amount: 5},
			{FromAddress: other, ToAddress: address, Amount: 3},
			{ToAddress: address, Amount: 50},
		},
	}

	client := &fakeClient{pendingBlock: block}

	pending, err := pendingOutgoing(context.Background(), client, address)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if pending != 15 {
		t.Fatalf("pending outgoing = %d, want 15", pending)
	}

	if w.Address != address {
		t.Fatal("unexpected wallet address")
	}
}

func TestPendingOutgoingHandlesEmptyPool(t *testing.T) {
	_, address := testWallet(t)

	for _, pendingErr := range []error{
		status.Error(codes.FailedPrecondition, "no transactions to add"),
		status.Error(codes.NotFound, "not found"),
	} {
		client := &fakeClient{pendingErr: pendingErr}

		pending, err := pendingOutgoing(context.Background(), client, address)
		if err != nil {
			t.Fatalf("expected empty pool, got error: %v", err)
		}

		if pending != 0 {
			t.Fatalf("pending outgoing = %d, want 0", pending)
		}
	}
}

func TestPendingOutgoingReturnsUnexpectedErrors(t *testing.T) {
	_, address := testWallet(t)

	client := &fakeClient{pendingErr: status.Error(codes.Internal, "boom")}

	if _, err := pendingOutgoing(context.Background(), client, address); err == nil {
		t.Fatal("expected unexpected errors to be returned")
	}
}

func TestTransactionStatus(t *testing.T) {
	ctx := context.Background()
	hash := "0xabc"

	confirmed := &fakeClient{confirmed: &pb.Tx{Hash: hash}}
	gotStatus, err := transactionStatus(ctx, confirmed, hash)
	if err != nil || gotStatus != "confirmed" {
		t.Fatalf("confirmed status = %q, err = %v", gotStatus, err)
	}

	pendingTx := &pb.Tx{Hash: hash}
	pending := &fakeClient{
		txErr:        status.Error(codes.NotFound, "not found"),
		pendingBlock: &pb.Block{Txs: []*pb.Tx{pendingTx}},
	}
	gotStatus, err = transactionStatus(ctx, pending, "0x"+"ab"+"c")
	if err != nil || gotStatus != "pending" {
		t.Fatalf("pending status = %q, err = %v", gotStatus, err)
	}

	missing := &fakeClient{txErr: status.Error(codes.NotFound, "not found")}
	gotStatus, err = transactionStatus(ctx, missing, hash)
	if err != nil || gotStatus != "not found" {
		t.Fatalf("missing status = %q, err = %v", gotStatus, err)
	}

	emptyPool := &fakeClient{
		txErr:      status.Error(codes.NotFound, "not found"),
		pendingErr: status.Error(codes.FailedPrecondition, "no transactions"),
	}
	gotStatus, err = transactionStatus(ctx, emptyPool, hash)
	if err != nil || gotStatus != "not found" {
		t.Fatalf("empty pool status = %q, err = %v", gotStatus, err)
	}

	broken := &fakeClient{txErr: status.Error(codes.Internal, "boom")}
	if _, err := transactionStatus(ctx, broken, hash); err == nil {
		t.Fatal("expected unexpected errors to be returned")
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
