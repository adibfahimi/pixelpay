package wallet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestSaveWalletCreatesOwnerOnlyFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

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
	t.Setenv(passphraseEnv, "")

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

func TestEncryptedWalletRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

	passphrase := "correct horse battery staple"

	w, err := generateWallet("localhost:3000", passphrase)
	if err != nil {
		t.Fatalf("failed to generate wallet: %v", err)
	}

	data, err := os.ReadFile(walletFile)
	if err != nil {
		t.Fatalf("failed to read wallet file: %v", err)
	}

	if strings.Contains(string(data), `"privateKey"`) {
		t.Fatal("encrypted wallet contains a plaintext private key field")
	}

	if strings.Contains(string(data), w.PrivateKey) {
		t.Fatal("encrypted wallet contains the plaintext private key")
	}

	var stored Wallet
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("failed to decode wallet file: %v", err)
	}

	if stored.EncryptedPrivateKey == "" || stored.Salt == "" || stored.Nonce == "" {
		t.Fatal("encrypted wallet is missing encryption metadata")
	}

	loaded, err := loadWallet("localhost:3000", passphrase)
	if err != nil {
		t.Fatalf("failed to load encrypted wallet: %v", err)
	}

	if loaded.PrivateKey != w.PrivateKey {
		t.Fatal("loaded private key does not match")
	}

	if loaded.Address != w.Address {
		t.Fatalf("loaded address = %s, want %s", loaded.Address, w.Address)
	}

	if _, err := loadWallet("localhost:3000", "wrong passphrase"); err == nil {
		t.Fatal("expected a wrong passphrase to be rejected")
	}

	if _, err := loadWallet("localhost:3000", ""); err == nil {
		t.Fatal("expected a missing passphrase to be rejected")
	}

	info, err := os.Stat(walletFile)
	if err != nil {
		t.Fatalf("failed to stat wallet file: %v", err)
	}

	if perm := info.Mode().Perm(); perm != walletFileMode {
		t.Fatalf("expected wallet permissions %o, got %o", walletFileMode, perm)
	}
}

func TestPlaintextWalletMigratesWhenPassphraseIsSet(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	plaintext := Wallet{
		PrivateKey: hexutil.Encode(crypto.FromECDSA(key)),
		NodeUrl:    "localhost:3000",
		Address:    crypto.PubkeyToAddress(key.PublicKey).Hex(),
	}

	if err := plaintext.save(""); err != nil {
		t.Fatalf("failed to save plaintext wallet: %v", err)
	}

	loaded, err := loadWallet("localhost:3000", "migration passphrase")
	if err != nil {
		t.Fatalf("failed to load and migrate wallet: %v", err)
	}

	if loaded.Address != plaintext.Address {
		t.Fatalf("loaded address = %s, want %s", loaded.Address, plaintext.Address)
	}

	data, err := os.ReadFile(walletFile)
	if err != nil {
		t.Fatalf("failed to read wallet file: %v", err)
	}

	if strings.Contains(string(data), `"privateKey"`) {
		t.Fatal("wallet was not migrated to the encrypted format")
	}

	reloaded, err := loadWallet("localhost:3000", "migration passphrase")
	if err != nil {
		t.Fatalf("failed to reload migrated wallet: %v", err)
	}

	if reloaded.Address != plaintext.Address {
		t.Fatalf("reloaded address = %s, want %s", reloaded.Address, plaintext.Address)
	}
}
