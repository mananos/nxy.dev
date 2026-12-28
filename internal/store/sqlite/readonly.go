package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/report"
)

// Reader reads nxy.db without writing: it never creates the file, runs no migration and holds no
// write lock. For commands that only report (stats, trend).
type Reader struct {
	db *sql.DB
}

// OpenReadOnly opens the database at path read-only. A missing file gives false and is not created.
func OpenReadOnly(ctx context.Context, path string) (*Reader, bool, error) {
	return openReader(ctx, path, "")
}

// openReader is OpenReadOnly with more of the parameters of the address.
func openReader(ctx context.Context, path, more string) (*Reader, bool, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	p := filepath.ToSlash(path)
	p = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(p)
	db, err := sql.Open("sqlite", "file:"+p+"?mode=ro&_pragma=busy_timeout(5000)"+more)
	if err != nil {
		return nil, false, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, false, err
	}
	return &Reader{db: db}, true, nil
}

// MemoryState is what is in the memory, as Inspect found it.
type MemoryState struct {
	Saved int // rules, learnings and notes
	Bytes int64
}

// Inspect reads how the memory at path is without writing nor creating any
// file. A missing one gives false; one of another format, ErrSchemaNewer or
// ErrSchemaOlder, as OpenShared.
func Inspect(ctx context.Context, path string) (MemoryState, bool, error) {
	var state MemoryState
	more := ""
	// with nothing left to write there, reading it as it is makes no file
	if _, err := os.Stat(path + "-wal"); errors.Is(err, os.ErrNotExist) {
		more = "&immutable=1"
	}
	r, exists, err := openReader(ctx, path, more)
	if err != nil || !exists {
		return state, exists, err
	}
	defer r.Close()
	for _, file := range []string{path, path + "-wal"} {
		if info, err := os.Stat(file); err == nil {
			state.Bytes += info.Size()
		}
	}
	migs, err := embeddedMigrations()
	if err != nil {
		return state, true, err
	}
	switch cur, err := currentVersion(ctx, r.db); {
	case err != nil:
		return state, true, err
	case cur > migs[len(migs)-1].version:
		return state, true, ErrSchemaNewer
	case cur < minSharedSchema:
		return state, true, ErrSchemaOlder
	}
	err = r.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM mem_rules WHERE deleted_at=0)
		+ (SELECT COUNT(*) FROM mem_learnings WHERE deleted_at=0)
		+ (SELECT COUNT(*) FROM mem_notes WHERE deleted_at=0)`).Scan(&state.Saved)
	return state, true, err
}

// Close releases the database.
func (r *Reader) Close() error { return r.db.Close() }

// FilterGroups is the filter summary of a session; empty when the database predates the table.
func (r *Reader) FilterGroups(ctx context.Context, checkout, session string) ([]report.FilterGroup, error) {
	var one int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='filter_sessions'`).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return queryFilterGroups(ctx, r.db, checkout, session)
}

// FilterSessionKey is a session of a checkout, as FilterGroupsMany keys its groups.
type FilterSessionKey struct{ Checkout, Session string }

// FilterGroupsMany is the filter groups of every given session in one query, by checkout and
// session, each in order of seq; empty when the database predates the table.
func (r *Reader) FilterGroupsMany(ctx context.Context, sessions []FilterSessionKey) (map[FilterSessionKey][]report.FilterGroup, error) {
	out := map[FilterSessionKey][]report.FilterGroup{}
	if len(sessions) == 0 {
		return out, nil
	}
	var one int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='filter_sessions'`).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	pairs := make([][2]string, len(sessions))
	for i, k := range sessions {
		pairs[i] = [2]string{k.Checkout, k.Session}
	}
	list, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	// by (checkout, session_id) pairs, so each one seeks on the index that leads with checkout
	rows, err := r.db.QueryContext(ctx,
		`SELECT checkout, session_id, engine, reason, kind, rows, chars, tokens FROM filter_sessions
		 WHERE (checkout, session_id) IN (SELECT value->>0, value->>1 FROM json_each(?))
		 ORDER BY checkout, session_id, seq`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k FilterSessionKey
		var g report.FilterGroup
		var kind string
		if err := rows.Scan(&k.Checkout, &k.Session, &g.Engine, &g.Reason, &kind, &g.Rows, &g.Chars, &g.Tokens); err != nil {
			return nil, err
		}
		g.Kind = kindValue(kind)
		out[k] = append(out[k], g)
	}
	return out, rows.Err()
}

// ReviewRuns sums the reviewer runs (reviewer and reviewer-quick) of the features linked to the
// session whose run overlaps [since, until] ms (0 = open: ended_at>=since and started_at<=until)
// by engine and model, an empty engine counting as agent; empty on a database older than the
// engine columns.
func (r *Reader) ReviewRuns(ctx context.Context, session string, since, until int64) ([]report.ReviewRun, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('agent_runs') WHERE name IN ('engine','cost_unknown')`).Scan(&n)
	if err != nil || n < 2 {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT COALESCE(NULLIF(engine,''),'agent') AS eng, model, COUNT(*), COALESCE(SUM(tokens_in),0), COALESCE(SUM(tokens_out),0),
		COALESCE(SUM(CASE WHEN cost_unknown=0 THEN cost_usd ELSE 0 END),0), COALESCE(SUM(cost_unknown),0)
		FROM agent_runs
		WHERE role IN ('reviewer','reviewer-quick')
		  AND feature_id IN (SELECT feature_id FROM session_features WHERE session_id=?)
		  AND (?=0 OR ended_at>=?) AND (?=0 OR started_at<=?)
		GROUP BY eng, model ORDER BY eng, model`, session, since, since, until, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []report.ReviewRun
	for rows.Next() {
		var x report.ReviewRun
		if err := rows.Scan(&x.Engine, &x.Model, &x.Runs, &x.TokensIn, &x.TokensOut, &x.USD, &x.Unknown); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SessionUsageRows gives the stored row of each path that has one; empty when the database
// predates the table.
func (r *Reader) SessionUsageRows(ctx context.Context, paths []string) (map[string]SessionUsageRow, error) {
	var one int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='session_usage'`).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]SessionUsageRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	return querySessionUsage(ctx, r.db, paths)
}
