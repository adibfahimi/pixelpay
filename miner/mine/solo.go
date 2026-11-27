package mine

import (
	"context"
	"log"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	"github.com/adibfahimi/pixelpay/utils"
)

const rpcTimeout = 30 * time.Second

func MineSolo(client pb.BlockchainServiceClient, address string) {
	for {
		log.Println("Getting block ...")

		ctx, cancel := context.WithTimeout(context.Background(), rpcTimeout)
		res, err := client.GetBlockToMine(ctx, &pb.Empty{})
		cancel()

		if err != nil {
			log.Printf("Error getting block: %v\n", err)
			time.Sleep(15 * time.Second)
			continue
		}

		block := res.Block

		if block == nil {
			log.Println("Error getting block: empty response")
			time.Sleep(15 * time.Second)
			continue
		}

		log.Println("Block received.")

		coinbaseTx := &pb.Tx{
			FromAddress: "",
			ToAddress:   address,
			Signature:   "",
			Hash:        "",
			Amount:      res.Reward,
			Timestamp:   utils.NowTimestamp(),
		}

		coinbaseTx.Hash = utils.CalculateTxHash(coinbaseTx)
		block.Txs = append(block.Txs, coinbaseTx)

		log.Println("Mining block ...")

		if err := utils.MineBlock(block); err != nil {
			log.Printf("Error mining block: %v\n", err)
			time.Sleep(15 * time.Second)
			continue
		}

		log.Println("Block mined. With nonce:", block.Nonce)

		ctx, cancel = context.WithTimeout(context.Background(), rpcTimeout)
		_, err = client.AddBlock(ctx, block)
		cancel()

		if err != nil {
			log.Printf("Error sending block: %v\n", err)
			time.Sleep(15 * time.Second)
			continue
		}

		log.Println("Block sent. Mining next block ...")
	}
}
