package wallet

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestSaveWalletCreatesOwnerOnlyFile(t *testing.T) {
	t.Chdir(t.TempDir())

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	w := &Wallet{
		PrivateKey: hexutil.Encode(crypto.FromECDSA(key)),
		NodeUrl:    "localhost:3000",
		Address:    crypto.PubkeyToAddress(key.PublicKey).Hex(),
	}

	w.SaveWallet()

	info, err := os.Stat(walletFile)
	if err != nil {
		t.Fatalf("wallet file was not created: %v", err)
	}

	if perm := info.Mode().Perm(); perm != walletFileMode {
		t.Fatalf("expected wallet permissions %o, got %o", walletFileMode, perm)
	}

	temporaryFiles, err := filepath.Glob(".wallet-*.tmp")
	if err != nil {
		t.Fatalf("failed to list temporary files: %v", err)
	}

	if len(temporaryFiles) != 0 {
		t.Fatalf("temporary wallet files were left behind: %v", temporaryFiles)
	}

	loaded := LoadWallet("localhost:3000")
	if loaded.Address != w.Address {
		t.Fatalf("expected address %s, got %s", w.Address, loaded.Address)
	}
}

func TestLoadWalletFixesOpenPermissions(t *testing.T) {
	t.Chdir(t.TempDir())

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	if err := os.WriteFile(walletFile, []byte(`{"privateKey":"`+hexutil.Encode(crypto.FromECDSA(key))+`"}`), 0o644); err != nil {
		t.Fatalf("failed to write wallet file: %v", err)
	}

	LoadWallet("localhost:3000")

	info, err := os.Stat(walletFile)
	if err != nil {
		t.Fatalf("failed to stat wallet file: %v", err)
	}

	if perm := info.Mode().Perm(); perm != walletFileMode {
		t.Fatalf("expected wallet permissions %o, got %o", walletFileMode, perm)
	}
}
