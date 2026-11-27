package walletclient

import (
	"context"
	"fmt"
	"strings"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"github.com/adibfahimi/pixelpay/internal/config"
	"github.com/adibfahimi/pixelpay/internal/wallet"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Send validates, signs, and submits a transaction.
func Send(ctx context.Context, client pb.BlockchainServiceClient, w wallet.Wallet, amount int64, fee int64, receiver string) (string, error) {
	if amount <= 0 {
		return "", fmt.Errorf("amount must be greater than zero")
	}

	if fee < config.MinTxFee {
		return "", fmt.Errorf("fee must be at least %d", config.MinTxFee)
	}

	if !blockchain.IsValidAddress(receiver) {
		return "", fmt.Errorf("invalid receiver address")
	}

	if amount+fee > w.Balance {
		return "", fmt.Errorf("you don't have enough balance (available: %d)", w.Balance)
	}

	tx := pb.Tx{
		FromAddress: w.Address,
		ToAddress:   receiver,
		Signature:   "",
		Hash:        "",
		Amount:      amount,
		Fee:         fee,
		Timestamp:   blockchain.NowTimestamp(),
		Nonce:       blockchain.NewNonce(),
	}

	tx.Hash = blockchain.CalculateTxHash(&tx)

	if err := w.SignTx(&tx); err != nil {
		return "", fmt.Errorf("an error occurred while signing tx: %w", err)
	}

	res, err := client.SendTx(ctx, &tx)
	if err != nil {
		return "", fmt.Errorf("an error occurred while sending tx: %w", err)
	}

	if res.Status != pb.TxResponse_PENDING {
		return "", fmt.Errorf("transaction failed: %s", res.TxHash)
	}

	return res.TxHash, nil
}

// History returns confirmed and pending transactions for an address.
func History(ctx context.Context, client pb.BlockchainServiceClient, address string, limit int32, offset int32) (*pb.AccountTxResponse, error) {
	if !blockchain.IsValidAddress(address) {
		return nil, fmt.Errorf("invalid address")
	}

	return client.ListAccountTransactions(ctx, &pb.AccountTxRequest{
		Address: address,
		Limit:   limit,
		Offset:  offset,
	})
}

// Status reports whether a transaction is pending, confirmed, or unknown.
func Status(ctx context.Context, client pb.BlockchainServiceClient, hash string) (string, error) {
	if hash == "" {
		return "", fmt.Errorf("transaction hash is required")
	}

	_, err := client.GetTxByHash(ctx, &pb.HashRequest{Hash: hash})
	if err == nil {
		return "confirmed", nil
	}

	if status.Code(err) != codes.NotFound {
		return "", fmt.Errorf("an error occurred while checking transaction: %w", err)
	}

	res, err := client.GetBlockToMine(ctx, &pb.Empty{})
	if err != nil {
		if status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.NotFound {
			return "not found", nil
		}

		return "", fmt.Errorf("an error occurred while checking pending transactions: %w", err)
	}

	if res.Block != nil {
		for _, tx := range res.Block.Txs {
			if strings.EqualFold(tx.Hash, hash) {
				return "pending", nil
			}
		}
	}

	return "not found", nil
}
