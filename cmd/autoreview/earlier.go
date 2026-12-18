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
// The ledger has each review, with its session when it has one and the
// time it ended, so it comes first. The PR's derived id comes last: it finds a review from a run with
// the ledger off.
func earlierSession(rc repo.Context, env func(string) string, inUse func(context.Context, string) bool) func(context.Context, int) (string, bool, error) {
	store := session.StoreIn(session.ConfigDir(env))
	return func(ctx context.Context, pr int) (string, bool, error) {
		records, err := ledgerRecords(env)
		if err != nil {
			return "", false, err
		}
		recorded := ledger.Sessions(records, rc.Slug(), pr)
		derived := session.ID(rc.Root, rc.Owner, rc.Name, pr)
		madeHere := func(id string) bool { return store.MadeIn(id, rc.Root) }
		found, err := session.Earlier(recorded, derived, pr, madeHere, session.Probe{
			Exists: store.Exists,
			InUse:  func(id string) bool { return inUse(ctx, id) },
		})
		return found.ID, found.Older, err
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
