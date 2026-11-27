package miner

import (
	"context"
	"log"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/internal/blockchain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	rpcTimeout = 30 * time.Second
	idleSleep  = time.Second
	retrySleep = 2 * time.Second
)

func isRetryable(err error) bool {
	code := status.Code(err)

	return code == codes.FailedPrecondition || code == codes.Aborted
}

func MineSolo(client pb.BlockchainServiceClient, address string) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), rpcTimeout)
		res, err := client.GetBlockToMine(ctx, &pb.Empty{})
		cancel()

		if err != nil {
			if isRetryable(err) {
				time.Sleep(idleSleep)
				continue
			}

			log.Printf("Error getting block: %v\n", err)
			time.Sleep(retrySleep)
			continue
		}

		block := res.Block

		if block == nil {
			log.Println("Error getting block: empty response")
			time.Sleep(retrySleep)
			continue
		}

		// The pending block may have been created when the previous block was
		// accepted. Timestamp it when mining actually starts.
		block.Timestamp = time.Now().Unix()

		coinbaseTx := &pb.Tx{
			FromAddress: "",
			ToAddress:   address,
			Signature:   "",
			Hash:        "",
			Amount:      res.Reward,
			Timestamp:   blockchain.NowTimestamp(),
			Nonce:       blockchain.NewNonce(),
		}

		coinbaseTx.Hash = blockchain.CalculateTxHash(coinbaseTx)
		block.Txs = append(block.Txs, coinbaseTx)

		if err := blockchain.MineBlock(block); err != nil {
			log.Printf("Error mining block: %v\n", err)
			time.Sleep(retrySleep)
			continue
		}

		ctx, cancel = context.WithTimeout(context.Background(), rpcTimeout)
		_, err = client.AddBlock(ctx, block)
		cancel()

		if err != nil {
			if isRetryable(err) {
				time.Sleep(idleSleep)
				continue
			}

			log.Printf("Error sending block: %v\n", err)
			time.Sleep(retrySleep)
			continue
		}

		log.Printf("Block %s mined and sent (nonce %d)", block.Hash, block.Nonce)
	}
}
