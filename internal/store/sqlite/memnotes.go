package sqlite

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// ---- notes ----

const noteCols = `id, short, folder, title, body, session, feature_id, created_at, updated_at, deleted_at, machine_id, branch, base, fork`

func scanNote(sc scanner) (memory.Note, error) {
	var n memory.Note
	err := sc.Scan(&n.ID, &n.Short, &n.Folder, &n.Title, &n.Body, &n.Session, &n.FeatureID,
		&n.CreatedAt, &n.UpdatedAt, &n.DeletedAt, &n.Machine, &n.Branch, &n.Base, &n.Fork)
	return n, err
}

func queryNotes(ctx context.Context, q queryer, where string, args ...any) ([]memory.Note, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+noteCols+` FROM mem_notes `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memory.Note
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func upsertNote(ctx context.Context, q queryer, n memory.Note) error {
	if stale, err := staleRow(ctx, q, "mem_notes", n.ID, n.UpdatedAt); err != nil || stale {
		return err
	}
	if n.Deleted() {
		n.Body = "" // a tombstone stays as a small row
	}
	_, err := q.ExecContext(ctx, `INSERT INTO mem_notes (`+noteCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET folder=excluded.folder, title=excluded.title, body=excluded.body,
		session=excluded.session, feature_id=excluded.feature_id, created_at=excluded.created_at,
		updated_at=excluded.updated_at, deleted_at=excluded.deleted_at, machine_id=excluded.machine_id,
		branch=excluded.branch, base=excluded.base, fork=excluded.fork`,
		n.ID, n.Short, n.Folder, n.Title, n.Body, n.Session, n.FeatureID, n.CreatedAt, n.UpdatedAt, n.DeletedAt, n.Machine,
		n.Branch, n.Base, n.Fork)
	return err
}

// SaveNote stores a temporary note. With an ID (a ULID or N2) it updates that note.
func (s *Store) SaveNote(ctx context.Context, n memory.Note) (memory.Note, error) {
	if err := memory.ValidateNote(n); err != nil {
		return memory.Note{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Note{}, err
	}
	defer tx.Rollback()
	t := s.now()
	now := t.UTC().UnixMilli()
	if n.ID != "" {
		id, err := resolveRef(ctx, tx, KindNote, n.ID)
		if err != nil {
			return memory.Note{}, err
		}
		cur, err := queryNotes(ctx, tx, `WHERE id=?`, id)
		if err != nil || len(cur) == 0 {
			return memory.Note{}, errors.Join(err, memory.ErrNotFound)
		}
		old := cur[0]
		old.Title, old.Body, old.UpdatedAt, old.Machine = n.Title, n.Body, now, s.machineID
		if n.Folder != "" {
			old.Folder = n.Folder
		}
		if n.Session != "" {
			old.Session = n.Session
		}
		if n.FeatureID != "" {
			old.FeatureID = n.FeatureID
		}
		if n.Branch != "" {
			old.Branch, old.Base, old.Fork = n.Branch, n.Base, n.Fork
		} else if n.OnBase {
			old.Branch, old.Base, old.Fork = "", "", ""
		}
		if err := upsertNote(ctx, tx, old); err != nil {
			return memory.Note{}, err
		}
		return old, tx.Commit()
	}
	if strings.TrimSpace(n.Folder) == "" {
		return memory.Note{}, errors.New("una nota necesita una carpeta")
	}
	n.ID, n.Machine = newULID(t, rand.Reader), s.machineID
	n.CreatedAt, n.UpdatedAt, n.DeletedAt = now, now, 0
	if n.Short, err = nextShort(ctx, tx, KindNote, "N"); err != nil {
		return memory.Note{}, err
	}
	if err := upsertNote(ctx, tx, n); err != nil {
		return memory.Note{}, err
	}
	return n, tx.Commit()
}

// Notes lists the live, not expired notes whose folder contains or is contained by folder
// (an empty folder lists them all), newest first.
func (s *Store) Notes(ctx context.Context, folder string, foldCase bool, now time.Time) ([]memory.Note, error) {
	all, err := queryNotes(ctx, s.db, `WHERE deleted_at=0 ORDER BY updated_at DESC, id`)
	if err != nil {
		return nil, err
	}
	var out []memory.Note
	for _, n := range all {
		if memory.NoteExpired(n, now) {
			continue
		}
		if folder != "" && !memory.FolderMatch(n.Folder, folder, foldCase) {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// DeleteNote marks a note as deleted (a tombstone, so the deletion can travel).
func (s *Store) DeleteNote(ctx context.Context, ref string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := resolveRef(ctx, tx, KindNote, ref)
	if err != nil {
		return err
	}
	now := s.nowMs()
	if _, err := tx.ExecContext(ctx, `UPDATE mem_notes SET deleted_at=?, updated_at=?, body='' WHERE id=?`, now, now, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Note reads one live note by N3 or ULID.
func (s *Store) Note(ctx context.Context, ref string) (memory.Note, error) {
	id, err := resolveRef(ctx, s.db, KindNote, ref)
	if err != nil {
		return memory.Note{}, err
	}
	got, err := queryNotes(ctx, s.db, `WHERE id=? AND deleted_at=0`, id)
	if err != nil {
		return memory.Note{}, err
	}
	if len(got) == 0 {
		return memory.Note{}, memory.ErrNotFound
	}
	return got[0], nil
}

// DeleteNotesOfFeature turns the live notes of a feature into tombstones and returns how many.
func (s *Store) DeleteNotesOfFeature(ctx context.Context, featureID string) (int, error) {
	if featureID == "" {
		return 0, nil
	}
	stamp := s.nowMs()
	res, err := s.db.ExecContext(ctx,
		`UPDATE mem_notes SET deleted_at=?, updated_at=?, body='' WHERE deleted_at=0 AND feature_id=?`, stamp, stamp, featureID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteNotesUnder turns the live notes whose folder is folder or inside it into tombstones and
// returns how many.
func (s *Store) DeleteNotesUnder(ctx context.Context, folder string, foldCase bool) (int, error) {
	if folder == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	all, err := queryNotes(ctx, tx, `WHERE deleted_at=0`)
	if err != nil {
		return 0, err
	}
	stamp, count := s.nowMs(), 0
	for _, n := range all {
		if !memory.FolderMatch(n.Folder, folder, foldCase) || len(n.Folder) < len(folder) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE mem_notes SET deleted_at=?, updated_at=?, body='' WHERE id=?`, stamp, stamp, n.ID); err != nil {
			return 0, err
		}
		count++
	}
	return count, tx.Commit()
}

// filterSessionTTL is how long the filter summary of a session is kept. It is longer than the 30
// days after which Claude Code deletes the transcripts, where trend gets its sessions from: a
// session without transcript no longer shows in trend or stats. Fixed, not configurable.
const filterSessionTTL = 90 * 24 * time.Hour

// agentRunTTL is how long the agent_runs rows are kept (same span as the filter summary).
const agentRunTTL = 90 * 24 * time.Hour

// SweepNotes turns the notes not updated for memory.NoteTTL into tombstones and returns how many.
// In the same pass it deletes the filter summary of the sessions whose last row is older than
// filterSessionTTL (the whole session, never single rows). legacy_filter_cursor is left alone, so
// what was swept is not imported again.
func (s *Store) SweepNotes(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.Add(-memory.NoteTTL).UTC().UnixMilli()
	stamp := s.nowMs()
	res, err := s.db.ExecContext(ctx,
		`UPDATE mem_notes SET deleted_at=?, updated_at=?, body='' WHERE deleted_at=0 AND updated_at<=?`, stamp, stamp, cutoff)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM filter_sessions WHERE (checkout, session_id) IN
		   (SELECT checkout, session_id FROM filter_sessions GROUP BY checkout, session_id HAVING MAX(updated_at) < ?)`,
		now.Add(-filterSessionTTL).UTC().UnixMilli()); err != nil {
		return int(n), err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM agent_runs WHERE ended_at < ?`,
		now.Add(-agentRunTTL).UTC().UnixMilli()); err != nil {
		return int(n), err
	}
	return int(n), nil
}
