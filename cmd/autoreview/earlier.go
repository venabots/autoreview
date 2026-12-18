package main

import (
	"context"
	"fmt"

	"github.com/venabots/autoreview/internal/ledger"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/session"
)

// earlierSession finds the session of a PR's last review in this checkout,
// for r on a PR this run has not reviewed.
//
// The ledger holds the session of every review. The PR's derived id comes
// last: it holds only the first review of the PR, because a later one that
// was not asked to continue runs in a session claude names. A review run
// with the ledger off is found by that id alone.
func earlierSession(rc repo.Context, env func(string) string, inUse func(context.Context, string) bool) func(context.Context, int) (string, error) {
	store := session.StoreIn(session.ConfigDir(env))
	return func(ctx context.Context, pr int) (string, error) {
		records, err := ledgerRecords(env)
		if err != nil {
			return "", err
		}
		ids := append(ledger.Sessions(records, rc.Slug(), pr), session.ID(rc.Root, rc.Owner, rc.Name, pr))
		return session.Earlier(ids, pr, session.Probe{
			Exists: func(id string) bool { return store.MadeIn(id, rc.Root) },
			InUse:  func(id string) bool { return inUse(ctx, id) },
		})
	}
}

// ledgerRecords is every record in the ledger, or none when it is off.
func ledgerRecords(env func(string) string) ([]ledger.Record, error) {
	path, ok := ledger.Path(env)
	if !ok {
		return nil, nil
	}
	records, err := ledger.Read(path)
	if err != nil {
		return nil, fmt.Errorf("reading the ledger: %w", err)
	}
	return records, nil
}
