package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// ---- export / import ----

func snapshotOf(ctx context.Context, q queryer, withNotes bool) (memory.Bundle, error) {
	var b memory.Bundle
	var err error
	if b.Rules, err = queryRules(ctx, q, `ORDER BY id`); err != nil {
		return b, err
	}
	if b.Features, err = loadFeatures(ctx, q, `ORDER BY id`); err != nil {
		return b, err
	}
	if b.Learnings, err = queryLearnings(ctx, q, `ORDER BY id`); err != nil {
		return b, err
	}
	if withNotes {
		if b.Notes, err = queryNotes(ctx, q, `ORDER BY id`); err != nil {
			return b, err
		}
	}
	return b, nil
}

// ExportBundle reads all the memory, tombstones included. Notes go only when includeNotes is set.
// Learning aliases are local and never exported.
func (s *Store) ExportBundle(ctx context.Context, includeNotes bool) (memory.Bundle, error) {
	b, err := snapshotOf(ctx, s.db, includeNotes)
	if err != nil {
		return memory.Bundle{}, err
	}
	b.Version, b.Machine, b.ExportedAt = memory.BundleVersion, s.machineID, s.nowMs()
	return b, nil
}

// MemorySnapshot is the local state memory.Merge compares an incoming bundle against: every row
// (tombstones included) and the learning aliases.
func (s *Store) MemorySnapshot(ctx context.Context) (memory.Snapshot, error) {
	b, err := snapshotOf(ctx, s.db, true)
	if err != nil {
		return memory.Snapshot{}, err
	}
	snap := memory.Snapshot{Rules: b.Rules, Features: b.Features, Learnings: b.Learnings, Notes: b.Notes}
	rows, err := s.db.QueryContext(ctx, `SELECT alias_id, learning_id, alias_updated_at, alias_seen FROM mem_learning_aliases ORDER BY alias_id`)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var a memory.Alias
		if err := rows.Scan(&a.ID, &a.Into, &a.UpdatedAt, &a.Seen); err != nil {
			return snap, err
		}
		snap.Aliases = append(snap.Aliases, a)
	}
	return snap, rows.Err()
}

// foldLearning adds an incoming duplicate to the local learning that absorbs it. The first time
// the whole incoming Seen is added; if the same ULID comes again with a newer UpdatedAt, only
// the growth since the last fold is added (alias_seen remembers it). The alias is local state.
func (s *Store) foldLearning(ctx context.Context, q queryer, into string, in memory.Learning, now int64) error {
	add := in.Seen
	var prev int
	err := q.QueryRowContext(ctx, `SELECT alias_seen FROM mem_learning_aliases WHERE alias_id=?`, in.ID).Scan(&prev)
	switch {
	case err == nil:
		add = max(0, in.Seen-prev)
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if _, err := q.ExecContext(ctx, `UPDATE mem_learnings SET seen=seen+?, last_seen_at=MAX(last_seen_at, ?) WHERE id=?`,
		add, in.LastSeenAt, into); err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO mem_learning_aliases (alias_id, learning_id, alias_updated_at, alias_seen) VALUES (?,?,?,?)
		ON CONFLICT(alias_id) DO UPDATE SET learning_id=excluded.learning_id, alias_updated_at=excluded.alias_updated_at,
		alias_seen=excluded.alias_seen`, in.ID, into, in.UpdatedAt, in.Seen)
	return err
}

// ApplyImport writes a memory.Diff in a single transaction: either all of it or nothing. Rows keep
// the machine and updated_at they came with; an alias that clashes is replaced by a fresh one.
func (s *Store) ApplyImport(ctx context.Context, d memory.Diff) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.nowMs()
	for _, c := range d.Features {
		if c.Kind == memory.New || c.Kind == memory.Changed {
			if err := upsertFeature(ctx, tx, c.Row); err != nil {
				return err
			}
		}
	}
	for _, c := range d.Rules {
		if c.Kind == memory.Skipped && c.Counters {
			if _, err := tx.ExecContext(ctx, `UPDATE mem_rules SET deliveries=MAX(deliveries, ?), citations=MAX(citations, ?),
				last_cited_at=MAX(last_cited_at, ?) WHERE id=?`, c.Row.Deliveries, c.Row.Citations, c.Row.LastCitedAt, c.Row.ID); err != nil {
				return err
			}
			continue
		}
		if c.Kind != memory.New && c.Kind != memory.Changed {
			continue
		}
		r := c.Row
		if c.Kind == memory.New {
			if r.Short, err = shortFor(ctx, tx, KindRule, r.Repo, r.Short, c.ReassignShort); err != nil {
				return err
			}
		}
		if err := upsertRule(ctx, tx, r); err != nil {
			return err
		}
	}
	for _, c := range d.Learnings {
		l := c.Row
		switch c.Kind {
		case memory.Skipped:
			if c.Counters {
				if _, err := tx.ExecContext(ctx, `UPDATE mem_learnings SET seen=MAX(seen, ?), last_seen_at=MAX(last_seen_at, ?) WHERE id=?`,
					l.Seen, l.LastSeenAt, l.ID); err != nil {
					return err
				}
			}
		case memory.Folded:
			if err := s.foldLearning(ctx, tx, c.FoldInto, l, now); err != nil {
				return err
			}
		case memory.New, memory.Changed:
			if c.Kind == memory.New {
				if !l.Deleted() {
					// two new rows of the same bundle can share a hash: the second folds into the first
					var dup string
					err := tx.QueryRowContext(ctx, `SELECT id FROM mem_learnings WHERE repo=? AND hash=? AND deleted_at=0 AND id<>?`,
						l.Repo, l.Hash, l.ID).Scan(&dup)
					if err == nil {
						if err := s.foldLearning(ctx, tx, dup, l, now); err != nil {
							return err
						}
						continue
					}
					if !errors.Is(err, sql.ErrNoRows) {
						return err
					}
				}
				if l.Short, err = shortFor(ctx, tx, KindLearning, l.Repo, l.Short, c.ReassignShort); err != nil {
					return err
				}
			}
			if c.Kind == memory.Changed && !l.Deleted() {
				// an edit or restore from the other machine may land on a hash a live local row holds:
				// fold it into that row and keep it as a tombstone instead of breaking the unique index
				var dup string
				err := tx.QueryRowContext(ctx, `SELECT id FROM mem_learnings WHERE repo=? AND hash=? AND deleted_at=0 AND id<>?`,
					l.Repo, l.Hash, l.ID).Scan(&dup)
				if err == nil {
					if err := s.foldLearning(ctx, tx, dup, l, now); err != nil {
						return err
					}
					l.DeletedAt = l.UpdatedAt
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
			if err := upsertLearning(ctx, tx, l); err != nil {
				return err
			}
		}
	}
	for _, c := range d.Notes {
		if c.Kind != memory.New && c.Kind != memory.Changed {
			continue
		}
		n := c.Row
		if c.Kind == memory.New {
			if n.Short, err = shortFor(ctx, tx, KindNote, "", n.Short, c.ReassignShort); err != nil {
				return err
			}
		}
		if err := upsertNote(ctx, tx, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}
