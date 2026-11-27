package wallet

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	cryptorand "crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"golang.org/x/crypto/argon2"
)

const (
	walletFile     = "wallet.json"
	walletFileMode = 0o600
	passphraseEnv  = "PIXELPAY_WALLET_PASSPHRASE"
	walletLockFile = ".wallet.lock"

	walletLockTimeout = 3 * time.Second
	walletLockStale   = time.Minute

	kdfTime    = 3
	kdfMemory  = 64 * 1024
	kdfThreads = 2
	keyLength  = 32
	saltLength = 16
)

var walletDir = "."

// SetDirectory changes the directory used for wallet.json and its lock file.
// It must be called before loading or saving a wallet.
func SetDirectory(dir string) {
	walletDir = dir
}

func walletPath() string {
	return filepath.Join(walletDir, walletFile)
}

func walletLockPath() string {
	return filepath.Join(walletDir, walletLockFile)
}

type Wallet struct {
	PrivateKey          string `json:"privateKey,omitempty"`
	EncryptedPrivateKey string `json:"encryptedPrivateKey,omitempty"`
	Salt                string `json:"salt,omitempty"`
	Nonce               string `json:"nonce,omitempty"`
	NodeUrl             string `json:"nodeUrl,omitempty"`
	Address             string `json:"address,omitempty"`
	Balance             int64  `json:"balance,omitempty"`
}

func acquireWalletLock(timeout time.Duration) (*os.File, error) {
	deadline := time.Now().Add(timeout)

	for {
		lock, err := os.OpenFile(walletLockPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return lock, nil
		}

		if !os.IsExist(err) {
			return nil, fmt.Errorf("create wallet lock: %w", err)
		}

		if info, statErr := os.Stat(walletLockPath()); statErr == nil && time.Since(info.ModTime()) > walletLockStale {
			os.Remove(walletLockPath())
			continue
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("wallet is locked by another process")
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func releaseWalletLock(lock *os.File) {
	lock.Close()
	os.Remove(walletLockPath())
}

func withWalletLock(fn func() error) error {
	lock, err := acquireWalletLock(walletLockTimeout)
	if err != nil {
		return err
	}
	defer releaseWalletLock(lock)

	return fn()
}

func generateWallet(nodeAddress string, passphrase string) (Wallet, error) {
	privateKey, err := crypto.GenerateKey()
	if err != nil {
		return Wallet{}, fmt.Errorf("generate private key: %w", err)
	}

	privateKeyBytes := crypto.FromECDSA(privateKey)

	publicKey := privateKey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return Wallet{}, fmt.Errorf("cannot assert public key type")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA).Hex()

	w := Wallet{
		PrivateKey: hexutil.Encode(privateKeyBytes),
		NodeUrl:    nodeAddress,
		Address:    address,
		Balance:    0,
	}

	if err := w.save(passphrase); err != nil {
		return Wallet{}, err
	}

	return w, nil
}

func LoadWallet(nodeAddress string) Wallet {
	return LoadWalletWithPassphrase(nodeAddress, os.Getenv(passphraseEnv))
}

func LoadWalletWithPassphrase(nodeAddress string, passphrase string) Wallet {
	w, err := LoadWalletE(nodeAddress, passphrase)
	if err != nil {
		log.Fatalf("failed to load wallet: %s", err)
	}

	return w
}

// LoadWalletE loads or creates a wallet and returns an error instead of
// terminating the process. This is used by the desktop GUI.
func LoadWalletE(nodeAddress string, passphrase string) (Wallet, error) {
	var w Wallet

	err := withWalletLock(func() error {
		var loadErr error
		w, loadErr = loadWallet(nodeAddress, passphrase)
		return loadErr
	})
	if err != nil {
		return Wallet{}, err
	}

	return w, nil
}

// CreateWalletE creates a brand-new wallet and refuses to overwrite an
// existing one.
func CreateWalletE(nodeAddress string, passphrase string) (Wallet, error) {
	var w Wallet

	err := withWalletLock(func() error {
		if Exists() {
			return fmt.Errorf("a wallet already exists in %s", walletPath())
		}

		var createErr error
		w, createErr = generateWallet(nodeAddress, passphrase)

		return createErr
	})
	if err != nil {
		return Wallet{}, err
	}

	return w, nil
}

// OpenWalletE opens an existing wallet. It never creates a new wallet.
func OpenWalletE(nodeAddress string, passphrase string) (Wallet, error) {
	var w Wallet

	err := withWalletLock(func() error {
		if !Exists() {
			return fmt.Errorf("no wallet found in %s", walletPath())
		}

		var loadErr error
		w, loadErr = loadWallet(nodeAddress, passphrase)

		return loadErr
	})
	if err != nil {
		return Wallet{}, err
	}

	return w, nil
}

// IsEncrypted reports whether the wallet file contains an encrypted private
// key. It returns false when no wallet exists.
func IsEncrypted() (bool, error) {
	data, err := os.ReadFile(walletPath())
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}

		return false, err
	}

	var stored struct {
		EncryptedPrivateKey string `json:"encryptedPrivateKey"`
	}

	if err := json.Unmarshal(data, &stored); err != nil {
		return false, err
	}

	return stored.EncryptedPrivateKey != "", nil
}

// Exists reports whether a wallet file is already present in the current
// directory.
func Exists() bool {
	_, err := os.Stat(walletPath())

	return err == nil
}

// Path returns the absolute path of the wallet file.
func Path() string {
	path, err := filepath.Abs(walletPath())
	if err != nil {
		return walletPath()
	}

	return path
}

func loadWallet(nodeAddress string, passphrase string) (Wallet, error) {
	info, err := os.Lstat(walletPath())

	if os.IsNotExist(err) {
		return generateWallet(nodeAddress, passphrase)
	}

	if err != nil {
		return Wallet{}, fmt.Errorf("stat wallet file: %w", err)
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return Wallet{}, fmt.Errorf("wallet file %s must not be a symlink", walletPath())
	}

	if !info.Mode().IsRegular() {
		return Wallet{}, fmt.Errorf("wallet file %s is not a regular file", walletPath())
	}

	if info.Mode().Perm()&0o077 != 0 {
		log.Printf("wallet file %s is readable by other users, fixing permissions", walletPath())

		if err := os.Chmod(walletPath(), walletFileMode); err != nil {
			return Wallet{}, fmt.Errorf("secure wallet file: %w", err)
		}
	}

	data, err := os.ReadFile(walletPath())
	if err != nil {
		return Wallet{}, fmt.Errorf("read wallet file: %w", err)
	}

	loadedWallet := Wallet{}
	if err := json.Unmarshal(data, &loadedWallet); err != nil {
		return Wallet{}, fmt.Errorf("decode wallet file: %w", err)
	}

	privateKeyHex, err := loadedWallet.privateKeyHex(passphrase)
	if err != nil {
		return Wallet{}, err
	}

	privateKeyBytes, err := hexutil.Decode(privateKeyHex)
	if err != nil {
		return Wallet{}, fmt.Errorf("decode private key: %w", err)
	}

	privateKey, err := crypto.ToECDSA(privateKeyBytes)
	if err != nil {
		return Wallet{}, fmt.Errorf("parse private key: %w", err)
	}

	publicKey := privateKey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return Wallet{}, fmt.Errorf("cannot assert public key type")
	}

	loadedWallet.PrivateKey = privateKeyHex
	wasEncrypted := loadedWallet.EncryptedPrivateKey != ""
	loadedWallet.EncryptedPrivateKey = ""
	loadedWallet.Salt = ""
	loadedWallet.Nonce = ""
	loadedWallet.Address = crypto.PubkeyToAddress(*publicKeyECDSA).Hex()
	loadedWallet.NodeUrl = nodeAddress

	// If a passphrase is configured and the wallet was stored in plaintext,
	// transparently migrate it to the encrypted format.
	if passphrase != "" && !wasEncrypted {
		encrypted := loadedWallet
		if err := encrypted.save(passphrase); err != nil {
			return Wallet{}, err
		}
	}

	return loadedWallet, nil
}

func (w *Wallet) privateKeyHex(passphrase string) (string, error) {
	if w.PrivateKey != "" {
		return w.PrivateKey, nil
	}

	if w.EncryptedPrivateKey == "" {
		return "", fmt.Errorf("wallet does not contain a private key")
	}

	if passphrase == "" {
		return "", fmt.Errorf("wallet is encrypted; set %s", passphraseEnv)
	}

	return decryptPrivateKey(w.EncryptedPrivateKey, w.Salt, w.Nonce, passphrase)
}

// SaveWallet writes the wallet atomically with owner-only permissions. If a
// passphrase is configured the private key is encrypted before it is written.
func (w *Wallet) SaveWallet() {
	err := withWalletLock(func() error {
		return w.save(os.Getenv(passphraseEnv))
	})
	if err != nil {
		log.Fatalf("failed to save wallet: %s", err)
	}
}

// ExportWallet copies the current wallet file to destination without
// overwriting an existing file. The exported file keeps owner-only permissions.
func ExportWallet(destination string) error {
	source, err := os.Open(walletPath())
	if err != nil {
		return fmt.Errorf("open wallet file: %w", err)
	}
	defer source.Close()

	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, walletFileMode)
	if err != nil {
		return fmt.Errorf("create export file: %w", err)
	}

	name := target.Name()
	exported := false
	defer func() {
		if !exported {
			os.Remove(name)
		}
	}()

	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return fmt.Errorf("copy wallet file: %w", err)
	}

	if err := target.Sync(); err != nil {
		target.Close()
		return fmt.Errorf("sync export file: %w", err)
	}

	if err := target.Close(); err != nil {
		return fmt.Errorf("close export file: %w", err)
	}

	exported = true

	return nil
}

// ImportWallet validates and copies a wallet file into the current directory.
// It refuses to overwrite an existing wallet.
func ImportWallet(source string) error {
	return ImportWalletWithPassphrase(source, os.Getenv(passphraseEnv))
}

func ImportWalletWithPassphrase(source string, passphrase string) error {
	return withWalletLock(func() error {
		return importWalletWithPassphrase(source, passphrase)
	})
}

func importWalletWithPassphrase(source string, passphrase string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("read import file: %w", err)
	}

	var imported Wallet
	if err := json.Unmarshal(data, &imported); err != nil {
		return fmt.Errorf("decode import file: %w", err)
	}

	if imported.PrivateKey == "" && imported.EncryptedPrivateKey == "" {
		return fmt.Errorf("import file does not contain a private key")
	}

	if _, err := imported.privateKeyHex(passphrase); err != nil {
		return fmt.Errorf("validate import file: %w", err)
	}

	target, err := os.OpenFile(walletPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, walletFileMode)
	if err != nil {
		return fmt.Errorf("create wallet file: %w", err)
	}

	importedFile := false
	defer func() {
		if !importedFile {
			os.Remove(walletPath())
		}
	}()

	if _, err := target.Write(data); err != nil {
		target.Close()
		return fmt.Errorf("write wallet file: %w", err)
	}

	if err := target.Sync(); err != nil {
		target.Close()
		return fmt.Errorf("sync wallet file: %w", err)
	}

	if err := target.Close(); err != nil {
		return fmt.Errorf("close wallet file: %w", err)
	}

	importedFile = true

	return nil
}

func (w *Wallet) save(passphrase string) error {
	if w.PrivateKey == "" {
		if w.EncryptedPrivateKey != "" {
			if passphrase == "" {
				return fmt.Errorf("wallet is encrypted; set %s", passphraseEnv)
			}

			return nil
		}

		return fmt.Errorf("wallet does not contain a private key")
	}

	stored := *w
	stored.EncryptedPrivateKey = ""
	stored.Salt = ""
	stored.Nonce = ""

	if passphrase != "" {
		encrypted, salt, nonce, err := encryptPrivateKey(w.PrivateKey, passphrase)
		if err != nil {
			return err
		}

		stored.PrivateKey = ""
		stored.EncryptedPrivateKey = encrypted
		stored.Salt = salt
		stored.Nonce = nonce
	}

	data, err := json.MarshalIndent(&stored, "", "\t")
	if err != nil {
		return fmt.Errorf("encode wallet file: %w", err)
	}

	data = append(data, '\n')

	return writeWalletFile(data)
}

func encryptPrivateKey(privateKey string, passphrase string) (string, string, string, error) {
	salt := make([]byte, saltLength)
	if _, err := cryptorand.Read(salt); err != nil {
		return "", "", "", fmt.Errorf("generate salt: %w", err)
	}

	key := argon2.IDKey([]byte(passphrase), salt, kdfTime, kdfMemory, kdfThreads, keyLength)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", "", fmt.Errorf("create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", "", fmt.Errorf("create gcm: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := cryptorand.Read(nonce); err != nil {
		return "", "", "", fmt.Errorf("generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, []byte(privateKey), nil)

	return base64.StdEncoding.EncodeToString(ciphertext),
		base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(nonce),
		nil
}

func decryptPrivateKey(encrypted string, salt string, nonce string, passphrase string) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", fmt.Errorf("decode encrypted private key: %w", err)
	}

	saltBytes, err := base64.StdEncoding.DecodeString(salt)
	if err != nil {
		return "", fmt.Errorf("decode salt: %w", err)
	}

	nonceBytes, err := base64.StdEncoding.DecodeString(nonce)
	if err != nil {
		return "", fmt.Errorf("decode nonce: %w", err)
	}

	key := argon2.IDKey([]byte(passphrase), saltBytes, kdfTime, kdfMemory, kdfThreads, keyLength)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}

	if len(nonceBytes) != gcm.NonceSize() {
		return "", fmt.Errorf("invalid nonce length")
	}

	plaintext, err := gcm.Open(nil, nonceBytes, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt wallet (wrong passphrase?)")
	}

	return string(plaintext), nil
}

func writeWalletFile(data []byte) error {
	file, err := os.CreateTemp(walletDir, ".wallet-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary wallet file: %w", err)
	}

	name := file.Name()
	saved := false

	defer func() {
		if !saved {
			os.Remove(name)
		}
	}()

	if err := file.Chmod(walletFileMode); err != nil {
		file.Close()
		return fmt.Errorf("secure wallet file: %w", err)
	}

	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write wallet file: %w", err)
	}

	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync wallet file: %w", err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("close wallet file: %w", err)
	}

	if err := os.Rename(name, walletPath()); err != nil {
		return fmt.Errorf("replace wallet file: %w", err)
	}

	saved = true

	return nil
}
