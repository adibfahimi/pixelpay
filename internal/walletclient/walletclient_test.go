package walletclient

import (
	"context"
	"strings"
	"testing"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/adibfahimi/pixelpay/internal/wallet"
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

	history    *pb.AccountTxResponse
	historyErr error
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

func (f *fakeClient) ListAccountTransactions(ctx context.Context, in *pb.AccountTxRequest, opts ...grpc.CallOption) (*pb.AccountTxResponse, error) {
	if f.historyErr != nil {
		return nil, f.historyErr
	}

	return f.history, nil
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

	txHash, err := Send(context.Background(), client, w, 10, config.MinTxFee, recipient)
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}

	if txHash != "0xabc" {
		t.Fatalf("tx hash = %s, want 0xabc", txHash)
	}

	if client.sent == nil {
		t.Fatal("transaction was not sent")
	}

	if err := blockchain.IsValidTx(client.sent); err != nil {
		t.Fatalf("sent transaction is invalid: %v", err)
	}

	if client.sent.Amount != 10 {
		t.Fatalf("amount = %d, want 10", client.sent.Amount)
	}

	if client.sent.Fee != config.MinTxFee {
		t.Fatalf("fee = %d, want %d", client.sent.Fee, config.MinTxFee)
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

			_, err := Send(context.Background(), client, w, 10, config.MinTxFee, recipient)
			if err == nil {
				t.Fatal("expected an error")
			}

			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error %q does not contain %q", err, test.want)
			}
		})
	}
}

func TestTransactionStatus(t *testing.T) {
	ctx := context.Background()
	hash := "0xabc"

	confirmed := &fakeClient{confirmed: &pb.Tx{Hash: hash}}
	gotStatus, err := Status(ctx, confirmed, hash)
	if err != nil || gotStatus != "confirmed" {
		t.Fatalf("confirmed status = %q, err = %v", gotStatus, err)
	}

	pendingTx := &pb.Tx{Hash: hash}
	pending := &fakeClient{
		txErr:        status.Error(codes.NotFound, "not found"),
		pendingBlock: &pb.Block{Txs: []*pb.Tx{pendingTx}},
	}
	gotStatus, err = Status(ctx, pending, "0x"+"ab"+"c")
	if err != nil || gotStatus != "pending" {
		t.Fatalf("pending status = %q, err = %v", gotStatus, err)
	}

	missing := &fakeClient{txErr: status.Error(codes.NotFound, "not found")}
	gotStatus, err = Status(ctx, missing, hash)
	if err != nil || gotStatus != "not found" {
		t.Fatalf("missing status = %q, err = %v", gotStatus, err)
	}

	emptyPool := &fakeClient{
		txErr:      status.Error(codes.NotFound, "not found"),
		pendingErr: status.Error(codes.FailedPrecondition, "no transactions"),
	}
	gotStatus, err = Status(ctx, emptyPool, hash)
	if err != nil || gotStatus != "not found" {
		t.Fatalf("empty pool status = %q, err = %v", gotStatus, err)
	}

	broken := &fakeClient{txErr: status.Error(codes.Internal, "boom")}
	if _, err := Status(ctx, broken, hash); err == nil {
		t.Fatal("expected unexpected errors to be returned")
	}
}

func TestSendTransactionValidatesInput(t *testing.T) {
	w, _ := testWallet(t)
	_, recipient := testWallet(t)

	if _, err := Send(context.Background(), &fakeClient{}, w, 0, config.MinTxFee, recipient); err == nil {
		t.Fatal("expected zero amount to be rejected")
	}

	if _, err := Send(context.Background(), &fakeClient{}, w, -1, config.MinTxFee, recipient); err == nil {
		t.Fatal("expected negative amount to be rejected")
	}

	if _, err := Send(context.Background(), &fakeClient{}, w, 10, 0, recipient); err == nil {
		t.Fatal("expected zero fee to be rejected")
	}

	if _, err := Send(context.Background(), &fakeClient{}, w, 10, config.MinTxFee, "0x123"); err == nil {
		t.Fatal("expected invalid receiver to be rejected")
	}

	client := &fakeClient{}
	if _, err := Send(context.Background(), client, w, w.Balance+1, config.MinTxFee, recipient); err == nil {
		t.Fatal("expected insufficient balance to be rejected")
	}

	if client.sent != nil {
		t.Fatal("invalid transaction was sent to the node")
	}
}

func TestHistory(t *testing.T) {
	_, address := testWallet(t)

	client := &fakeClient{
		history: &pb.AccountTxResponse{
			Transactions: []*pb.AccountTx{{Hash: "0xabc", Direction: "received", Amount: 10}},
			Total:        1,
		},
	}

	result, err := History(context.Background(), client, address, 10, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Total != 1 || len(result.Transactions) != 1 {
		t.Fatalf("unexpected history: %+v", result)
	}

	if _, err := History(context.Background(), client, "0x123", 10, 0); err == nil {
		t.Fatal("expected invalid address to be rejected")
	}
}
