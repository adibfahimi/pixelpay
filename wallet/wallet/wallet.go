package wallet

import (
	"crypto/ecdsa"
	"encoding/json"
	"log"
	"os"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	walletFile     = "./wallet.json"
	walletFileMode = 0o600
)

type Wallet struct {
	PrivateKey string `json:"privateKey"`
	NodeUrl    string `json:"nodeUrl"`
	Address    string `json:"address"`
	Balance    int64  `json:"balance"`
}

func generateWallet(nodeAddress string) Wallet {
	privateKey, err := crypto.GenerateKey()
	if err != nil {
		log.Fatal(err)
	}

	privateKeyBytes := crypto.FromECDSA(privateKey)

	publicKey := privateKey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		log.Fatal("cannot assert type: publicKey is not of type *ecdsa.PublicKey")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA).Hex()

	w := Wallet{
		PrivateKey: hexutil.Encode(privateKeyBytes),
		NodeUrl:    nodeAddress,
		Address:    address,
		Balance:    0,
	}

	w.SaveWallet()

	return w
}

func LoadWallet(nodeAddress string) Wallet {
	info, err := os.Lstat(walletFile)

	if os.IsNotExist(err) {
		return generateWallet(nodeAddress)
	}

	if err != nil {
		log.Fatalf("failed to stat wallet file: %s", err)
	}

	if info.Mode()&os.ModeSymlink != 0 {
		log.Fatalf("wallet file %s must not be a symlink", walletFile)
	}

	if !info.Mode().IsRegular() {
		log.Fatalf("wallet file %s is not a regular file", walletFile)
	}

	if info.Mode().Perm()&0o077 != 0 {
		log.Printf("wallet file %s is readable by other users, fixing permissions", walletFile)

		if err := os.Chmod(walletFile, walletFileMode); err != nil {
			log.Fatalf("failed to secure wallet file: %s", err)
		}
	}

	file, err := os.Open(walletFile)
	if err != nil {
		log.Fatalf("failed opening wallet file: %s", err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)

	loadedWallet := Wallet{}
	if err := decoder.Decode(&loadedWallet); err != nil {
		log.Fatalf("failed to decode wallet file: %s", err)
	}

	if loadedWallet.PrivateKey == "" {
		log.Fatal("wallet file does not contain a private key")
	}

	privateKeyBytes, err := hexutil.Decode(loadedWallet.PrivateKey)
	if err != nil {
		log.Fatal(err)
	}

	privateKey, err := crypto.ToECDSA(privateKeyBytes)
	if err != nil {
		log.Fatal(err)
	}

	publicKey := privateKey.Public()

	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		log.Fatal("cannot assert type: publicKey is not of type *ecdsa.PublicKey")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA).Hex()

	loadedWallet.Address = address
	loadedWallet.NodeUrl = nodeAddress

	return loadedWallet
}

// SaveWallet writes the wallet atomically with owner-only permissions. The
// private key is stored in plain text, so the file must never be group or
// world readable.
func (w *Wallet) SaveWallet() {
	data, err := json.MarshalIndent(w, "", "\t")
	if err != nil {
		log.Fatalf("failed to encode wallet file: %s", err)
	}

	data = append(data, '\n')

	tmpFile, err := os.CreateTemp(".", ".wallet-*.tmp")
	if err != nil {
		log.Fatalf("failed creating temporary wallet file: %s", err)
	}

	tmpName := tmpFile.Name()
	saved := false
	defer func() {
		if !saved {
			os.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(walletFileMode); err != nil {
		tmpFile.Close()
		log.Fatalf("failed securing wallet file: %s", err)
	}

	if _, err := tmpFile.Write(data); err != nil {
		tmpFile.Close()
		log.Fatalf("failed writing wallet file: %s", err)
	}

	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close()
		log.Fatalf("failed syncing wallet file: %s", err)
	}

	if err := tmpFile.Close(); err != nil {
		log.Fatalf("failed closing wallet file: %s", err)
	}

	if err := os.Rename(tmpName, walletFile); err != nil {
		log.Fatalf("failed replacing wallet file: %s", err)
	}

	saved = true
}
