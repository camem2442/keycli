package app

import (
	"context"
	"errors"

	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/backend/file"
	"github.com/camem2442/keycli/internal/ledger"
)

// LedgerHMACKey unlocks the file store and returns the ledger HMAC key.
func (a *App) LedgerHMACKey(ctx context.Context) ([]byte, error) {
	store, err := a.FileStore(ctx)
	if err != nil {
		return nil, err
	}
	ok, reason, err := store.Available(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		if reason != "" {
			return nil, errors.New(reason)
		}
		return nil, file.ErrNoStoreIdentity
	}
	return store.LedgerHMACKey()
}

// LedgerFile returns the ledger at ~/.kc/ledger.json.
func (a *App) LedgerFile() ledger.File {
	return ledger.File{Path: ledger.Path(a.Home)}
}

// FileStore returns the configured transfer store instance.
func (a *App) FileStore(ctx context.Context) (backend.TransferStore, error) {
	fs := a.Resolver.FileStore()
	if fs == nil {
		return nil, file.ErrNoStoreIdentity
	}
	return fs, nil
}
