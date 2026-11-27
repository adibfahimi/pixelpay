package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	pb "github.com/adibfahimi/pixelpay/api"
	pixelpayclient "github.com/adibfahimi/pixelpay/internal/client"
	"github.com/adibfahimi/pixelpay/internal/wallet"
	"github.com/adibfahimi/pixelpay/internal/walletclient"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"google.golang.org/grpc"
)

type Settings struct {
	NodeAddress   string `json:"nodeAddress"`
	Token         string `json:"token,omitempty"`
	TLSCA         string `json:"tlsCA,omitempty"`
	TLSServerName string `json:"tlsServerName,omitempty"`
}

type State struct {
	HasWallet     bool   `json:"hasWallet"`
	Unlocked      bool   `json:"unlocked"`
	Encrypted     bool   `json:"encrypted"`
	Address       string `json:"address"`
	Balance       int64  `json:"balance"`
	Pending       int64  `json:"pending"`
	Available     int64  `json:"available"`
	NodeAddress   string `json:"nodeAddress"`
	TLSCA         string `json:"tlsCA"`
	TLSServerName string `json:"tlsServerName"`
	TokenSet      bool   `json:"tokenSet"`
	Connected     bool   `json:"connected"`
	Error         string `json:"error"`
	DataDir       string `json:"dataDir"`
	WalletPath    string `json:"walletPath"`
}

type HistoryEntry struct {
	Hash         string `json:"hash"`
	Direction    string `json:"direction"`
	Counterparty string `json:"counterparty"`
	Amount       int64  `json:"amount"`
	Fee          int64  `json:"fee"`
	Timestamp    int64  `json:"timestamp"`
	BlockHash    string `json:"blockHash"`
	BlockHeight  int64  `json:"blockHeight"`
	Pending      bool   `json:"pending"`
}

type HistoryResult struct {
	Transactions []HistoryEntry `json:"transactions"`
	Total        int32          `json:"total"`
}

type App struct {
	mu       sync.Mutex
	ctx      context.Context
	dataDir  string
	settings Settings

	conn      *grpc.ClientConn
	client    pb.BlockchainServiceClient
	wallet    *wallet.Wallet
	balance   int64
	pending   int64
	available int64
	connected bool
	lastError string
}

func NewApp() *App {
	dataDir, err := appDataDir()

	app := &App{
		dataDir: dataDir,
		settings: Settings{
			NodeAddress: "localhost:3000",
		},
	}

	if err != nil {
		app.lastError = fmt.Sprintf("failed to locate data directory: %v", err)
		return app
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		app.lastError = fmt.Sprintf("failed to create data directory: %v", err)
		return app
	}

	wallet.SetDirectory(dataDir)

	if err := app.loadSettings(); err != nil {
		app.lastError = fmt.Sprintf("failed to load settings: %v", err)
	}

	return app
}

func appDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(base, "PixelPay"), nil
}

func (a *App) settingsPath() string {
	return filepath.Join(a.dataDir, "settings.json")
}

func (a *App) loadSettings() error {
	data, err := os.ReadFile(a.settingsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return err
	}

	if settings.NodeAddress == "" {
		settings.NodeAddress = "localhost:3000"
	}

	a.settings = settings

	return nil
}

func (a *App) saveSettingsLocked() error {
	data, err := json.MarshalIndent(&a.settings, "", "  ")
	if err != nil {
		return err
	}

	data = append(data, '\n')

	temp, err := os.CreateTemp(a.dataDir, ".settings-*.tmp")
	if err != nil {
		return err
	}

	name := temp.Name()
	saved := false

	defer func() {
		if !saved {
			os.Remove(name)
		}
	}()

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}

	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}

	if err := temp.Close(); err != nil {
		return err
	}

	if err := os.Rename(name, a.settingsPath()); err != nil {
		return err
	}

	saved = true

	return nil
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ctx = ctx

	if err := a.connectLocked(); err != nil {
		a.lastError = err.Error()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.conn != nil {
		a.conn.Close()
		a.conn = nil
		a.client = nil
	}
}

func normalizeNodeAddress(address string) string {
	address = strings.TrimSpace(address)
	address = strings.TrimPrefix(address, "http://")
	address = strings.TrimPrefix(address, "https://")

	return address
}

func (a *App) connectLocked() error {
	if a.conn != nil {
		a.conn.Close()
		a.conn = nil
		a.client = nil
	}

	conn, err := pixelpayclient.Dial(a.settings.NodeAddress, pixelpayclient.Options{
		Token:         a.settings.Token,
		TLSCA:         a.settings.TLSCA,
		TLSServerName: a.settings.TLSServerName,
	})
	if err != nil {
		a.connected = false
		return err
	}

	a.conn = conn
	a.client = pb.NewBlockchainServiceClient(conn)

	return nil
}

func (a *App) refreshAccountLocked() error {
	if a.wallet == nil || a.client == nil {
		return nil
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	account, err := a.client.GetAccount(ctx, &pb.AddressRequest{Address: a.wallet.Address})
	if err != nil {
		a.connected = false
		a.lastError = err.Error()

		return err
	}

	a.connected = true
	a.lastError = ""
	a.balance = account.Balance
	a.pending = account.Pending
	a.available = account.Available
	a.wallet.Balance = account.Balance

	return nil
}

func (a *App) stateLocked() State {
	encrypted, _ := wallet.IsEncrypted()

	state := State{
		HasWallet:     wallet.Exists(),
		Unlocked:      a.wallet != nil,
		Encrypted:     encrypted,
		NodeAddress:   a.settings.NodeAddress,
		TLSCA:         a.settings.TLSCA,
		TLSServerName: a.settings.TLSServerName,
		TokenSet:      a.settings.Token != "",
		Connected:     a.connected,
		Error:         a.lastError,
		DataDir:       a.dataDir,
		WalletPath:    wallet.Path(),
	}

	if a.wallet != nil {
		state.Address = a.wallet.Address
		state.Balance = a.balance
		state.Pending = a.pending
		state.Available = a.available
	}

	return state
}

// GetState returns the current UI state.
func (a *App) GetState() State {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.wallet != nil && a.client != nil {
		_ = a.refreshAccountLocked()
	}

	return a.stateLocked()
}

// Refresh reloads the account state.
func (a *App) Refresh() State {
	return a.GetState()
}

// CreateWallet creates a new wallet and refuses to overwrite an existing one.
func (a *App) CreateWallet(passphrase string) (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	w, err := wallet.CreateWalletE(a.settings.NodeAddress, passphrase)
	if err != nil {
		a.lastError = err.Error()
		return a.stateLocked(), err
	}

	return a.afterWalletLocked(w), nil
}

// Unlock opens an existing wallet. It never creates a new wallet.
func (a *App) Unlock(passphrase string) (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	w, err := wallet.OpenWalletE(a.settings.NodeAddress, passphrase)
	if err != nil {
		a.lastError = err.Error()
		return a.stateLocked(), err
	}

	return a.afterWalletLocked(w), nil
}

func (a *App) afterWalletLocked(w wallet.Wallet) State {
	a.wallet = &w
	a.lastError = ""

	if a.client == nil {
		if err := a.connectLocked(); err != nil {
			a.lastError = err.Error()
		} else {
			_ = a.refreshAccountLocked()
		}
	} else {
		_ = a.refreshAccountLocked()
	}

	return a.stateLocked()
}

// ImportWallet prompts for a wallet file and imports it.
func (a *App) ImportWallet(passphrase string) (State, error) {
	if a.ctx == nil {
		return a.GetState(), fmt.Errorf("application is not ready")
	}

	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Import PixelPay wallet",
		Filters: []runtime.FileFilter{
			{DisplayName: "Wallet JSON", Pattern: "*.json"},
		},
	})
	if err != nil {
		return a.GetState(), err
	}

	if path == "" {
		return a.GetState(), nil
	}

	if err := wallet.ImportWalletWithPassphrase(path, passphrase); err != nil {
		return a.GetState(), err
	}

	return a.Unlock(passphrase)
}

// ExportWallet prompts for a destination and exports the wallet file.
func (a *App) ExportWallet() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("application is not ready")
	}

	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export PixelPay wallet",
		DefaultFilename: "pixelpay-wallet-backup.json",
		Filters: []runtime.FileFilter{
			{DisplayName: "Wallet JSON", Pattern: "*.json"},
		},
	})
	if err != nil || path == "" {
		return "", err
	}

	if err := wallet.ExportWallet(path); err != nil {
		return "", err
	}

	return path, nil
}

// CopyAddress copies the active wallet address to the clipboard.
func (a *App) CopyAddress() error {
	a.mu.Lock()
	address := ""
	if a.wallet != nil {
		address = a.wallet.Address
	}
	a.mu.Unlock()

	if address == "" {
		return fmt.Errorf("wallet is locked")
	}

	return runtime.ClipboardSetText(a.ctx, address)
}

// Lock clears the decrypted wallet from memory.
func (a *App) Lock() State {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.wallet = nil
	a.balance = 0
	a.pending = 0
	a.available = 0
	a.connected = false
	a.lastError = ""

	return a.stateLocked()
}

// SaveSettings persists connection settings and reconnects.
func (a *App) SaveSettings(nodeAddress string, token string, tlsCA string, tlsServerName string, clearToken bool) (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	nodeAddress = normalizeNodeAddress(nodeAddress)
	if nodeAddress == "" {
		return a.stateLocked(), fmt.Errorf("node address is required")
	}

	a.settings.NodeAddress = nodeAddress
	a.settings.TLSCA = strings.TrimSpace(tlsCA)
	a.settings.TLSServerName = strings.TrimSpace(tlsServerName)

	if clearToken {
		a.settings.Token = ""
	} else if token != "" {
		a.settings.Token = token
	}

	if err := a.saveSettingsLocked(); err != nil {
		return a.stateLocked(), err
	}

	if err := a.connectLocked(); err != nil {
		a.lastError = err.Error()
		return a.stateLocked(), err
	}

	if a.wallet != nil {
		_ = a.refreshAccountLocked()
	}

	return a.stateLocked(), nil
}

// Send signs and submits a transaction.
func (a *App) Send(receiver string, amount int64, fee int64) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.wallet == nil {
		return "", fmt.Errorf("wallet is locked")
	}

	if a.client == nil {
		return "", fmt.Errorf("node is not connected")
	}

	if err := a.refreshAccountLocked(); err != nil {
		return "", fmt.Errorf("refresh account: %w", err)
	}

	w := *a.wallet
	w.Balance = a.available

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	return walletclient.Send(ctx, a.client, w, amount, fee, receiver)
}

// History returns confirmed and pending transactions for the active wallet.
func (a *App) History(limit int32, offset int32) (HistoryResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.wallet == nil {
		return HistoryResult{}, fmt.Errorf("wallet is locked")
	}

	if a.client == nil {
		return HistoryResult{}, fmt.Errorf("node is not connected")
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	response, err := a.client.ListAccountTransactions(ctx, &pb.AccountTxRequest{
		Address: a.wallet.Address,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return HistoryResult{}, err
	}

	result := HistoryResult{
		Transactions: make([]HistoryEntry, 0, len(response.Transactions)),
		Total:        response.Total,
	}

	for _, tx := range response.Transactions {
		counterparty := tx.ToAddress

		switch tx.Direction {
		case "received":
			counterparty = tx.FromAddress
		case "mined":
			counterparty = ""
		case "self":
			counterparty = tx.ToAddress
		}

		result.Transactions = append(result.Transactions, HistoryEntry{
			Hash:         tx.Hash,
			Direction:    tx.Direction,
			Counterparty: counterparty,
			Amount:       tx.Amount,
			Fee:          tx.Fee,
			Timestamp:    tx.Timestamp,
			BlockHash:    tx.BlockHash,
			BlockHeight:  tx.BlockHeight,
			Pending:      tx.Pending,
		})
	}

	return result, nil
}

// Status reports whether a transaction is pending, confirmed, or unknown.
func (a *App) Status(hash string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.client == nil {
		return "", fmt.Errorf("node is not connected")
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}

	return walletclient.Status(ctx, a.client, hash)
}
