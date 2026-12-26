package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrSchemaOlder means the database predates what OpenShared can use without migrating it.
var ErrSchemaOlder = errors.New("la base de datos es de un nxy más viejo que el que este binario puede usar")

// minSharedSchema is the oldest schema whose memory tables this binary reads and writes as they are.
const minSharedSchema = 16

// FormatSince is the first version of nxy whose database is of formatSchema, the latest: an
// installation older than it cannot open what this one writes. A new migration moves both.
const (
	FormatSince  = "2.9.0"
	formatSchema = 24
)

// OpenShared opens the database that another installation of nxy owns too, so it never migrates an
// existing one: from minSharedSchema up to the latest it is used as it is; a newer one gives
// ErrSchemaNewer and an older one ErrSchemaOlder, both without writing to it. A missing database is
// created by Open.
func OpenShared(ctx context.Context, path string, now func() time.Time) (*Store, error) {
	migs, err := embeddedMigrations()
	if err != nil {
		return nil, err
	}
	r, exists, err := OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	if !exists {
		return openWith(ctx, path, now, migs)
	}
	var tables, cur int
	err = retryBusy(ctx, func() error {
		// The tables first: they are created in one transaction with their version.
		if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table'`).Scan(&tables); err != nil {
			return err
		}
		if tables == 0 {
			return nil
		}
		cur, err = currentVersion(ctx, r.db)
		return err
	})
	r.Close()
	// A file without the version table holds no schema at all.
	if err != nil && !strings.Contains(err.Error(), "no such table") {
		return nil, err
	}
	// Without any table there is nothing to migrate: it is being created, maybe by the other
	// installation right now, and Open creates under its own write lock.
	if tables == 0 {
		return openWith(ctx, path, now, migs)
	}
	latest := migs[len(migs)-1].version
	if cur > latest {
		return nil, fmt.Errorf("%w (base %d, binario %d)", ErrSchemaNewer, cur, latest)
	}
	if cur < minSharedSchema {
		return nil, fmt.Errorf("%w (base %d, mínimo %d)", ErrSchemaOlder, cur, minSharedSchema)
	}
	if now == nil {
		now = time.Now
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, now: now, maxAttempts: 40}
	if err := s.loadMachineID(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
