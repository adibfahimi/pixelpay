package wallet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestExportAndImportWallet(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

	w, err := generateWallet("localhost:3000", "")
	if err != nil {
		t.Fatalf("failed to generate wallet: %v", err)
	}

	backup := filepath.Join(t.TempDir(), "wallet-backup.json")

	if err := ExportWallet(backup); err != nil {
		t.Fatalf("failed to export wallet: %v", err)
	}

	info, err := os.Stat(backup)
	if err != nil {
		t.Fatalf("failed to stat exported wallet: %v", err)
	}

	if perm := info.Mode().Perm(); perm != walletFileMode {
		t.Fatalf("exported wallet permissions = %o, want %o", perm, walletFileMode)
	}

	if err := ExportWallet(backup); err == nil {
		t.Fatal("expected export to refuse overwriting an existing file")
	}

	if err := os.Remove(walletFile); err != nil {
		t.Fatalf("failed to remove wallet: %v", err)
	}

	if err := ImportWallet(backup); err != nil {
		t.Fatalf("failed to import wallet: %v", err)
	}

	loaded, err := loadWallet("localhost:3000", "")
	if err != nil {
		t.Fatalf("failed to load imported wallet: %v", err)
	}

	if loaded.Address != w.Address {
		t.Fatalf("imported address = %s, want %s", loaded.Address, w.Address)
	}

	if err := ImportWallet(backup); err == nil {
		t.Fatal("expected import to refuse overwriting an existing wallet")
	}
}

func TestImportWalletRejectsInvalidFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

	invalid := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(invalid, []byte(`{"address":"0x123"}`), 0o600); err != nil {
		t.Fatalf("failed to write invalid wallet: %v", err)
	}

	if err := ImportWallet(invalid); err == nil {
		t.Fatal("expected invalid wallet import to be rejected")
	}

	if _, err := os.Stat(walletFile); !os.IsNotExist(err) {
		t.Fatal("invalid import should not create a wallet file")
	}
}

func TestConcurrentWalletCreationUsesSingleWallet(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(passphraseEnv, "")

	const workers = 10

	addresses := make([]string, workers)
	start := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func(index int) {
			defer wg.Done()
			<-start
			w := LoadWalletWithPassphrase("localhost:3000", "")
			addresses[index] = w.Address
		}(i)
	}

	close(start)
	wg.Wait()

	for i := 1; i < workers; i++ {
		if addresses[i] != addresses[0] {
			t.Fatalf("worker %d created address %s, want %s", i, addresses[i], addresses[0])
		}
	}

	loaded, err := loadWallet("localhost:3000", "")
	if err != nil {
		t.Fatalf("failed to load wallet: %v", err)
	}

	if loaded.Address != addresses[0] {
		t.Fatalf("stored address = %s, want %s", loaded.Address, addresses[0])
	}
}

func TestWalletLockTimesOut(t *testing.T) {
	t.Chdir(t.TempDir())

	lock, err := acquireWalletLock(time.Second)
	if err != nil {
		t.Fatalf("failed to acquire lock: %v", err)
	}
	defer releaseWalletLock(lock)

	if _, err := acquireWalletLock(50 * time.Millisecond); err == nil {
		t.Fatal("expected second lock acquisition to time out")
	}
}

func TestCreateAndOpenWalletE(t *testing.T) {
	t.Chdir(t.TempDir())
	SetDirectory(".")
	t.Cleanup(func() { SetDirectory(".") })

	if _, err := OpenWalletE("localhost:3000", ""); err == nil {
		t.Fatal("expected opening a missing wallet to fail")
	}

	w, err := CreateWalletE("localhost:3000", "secret")
	if err != nil {
		t.Fatalf("failed to create wallet: %v", err)
	}

	encrypted, err := IsEncrypted()
	if err != nil {
		t.Fatalf("failed to inspect wallet: %v", err)
	}

	if !encrypted {
		t.Fatal("expected the new wallet to be encrypted")
	}

	if _, err := CreateWalletE("localhost:3000", "secret"); err == nil {
		t.Fatal("expected creating over an existing wallet to fail")
	}

	if _, err := OpenWalletE("localhost:3000", "wrong"); err == nil {
		t.Fatal("expected the wrong passphrase to fail")
	}

	opened, err := OpenWalletE("localhost:3000", "secret")
	if err != nil {
		t.Fatalf("failed to open wallet: %v", err)
	}

	if opened.Address != w.Address {
		t.Fatalf("opened address = %s, want %s", opened.Address, w.Address)
	}
}

func TestWalletDirectoryIsConfigurable(t *testing.T) {
	dir := t.TempDir()
	SetDirectory(dir)
	t.Cleanup(func() { SetDirectory(".") })

	w, err := generateWallet("localhost:3000", "")
	if err != nil {
		t.Fatalf("failed to generate wallet: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "wallet.json")); err != nil {
		t.Fatalf("wallet was not created in the configured directory: %v", err)
	}

	loaded, err := loadWallet("localhost:3000", "")
	if err != nil {
		t.Fatalf("failed to load wallet: %v", err)
	}

	if loaded.Address != w.Address {
		t.Fatalf("loaded address = %s, want %s", loaded.Address, w.Address)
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
