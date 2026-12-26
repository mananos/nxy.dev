package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// ---- learnings ----

const learningCols = `id, short, repo, text, files, feature_id, hash, seen, last_seen_at, obsolete_at, promoted_to, created_at, updated_at, deleted_at, machine_id`

func scanLearning(sc scanner) (memory.Learning, error) {
	var l memory.Learning
	var files string
	err := sc.Scan(&l.ID, &l.Short, &l.Repo, &l.Text, &files, &l.FeatureID, &l.Hash, &l.Seen, &l.LastSeenAt,
		&l.ObsoleteAt, &l.PromotedTo, &l.CreatedAt, &l.UpdatedAt, &l.DeletedAt, &l.Machine, &l.KeptAt)
	l.Files = decodeStrings(files)
	return l, err
}

func queryLearnings(ctx context.Context, q queryer, where string, args ...any) ([]memory.Learning, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+learningCols+`, kept_at FROM mem_learnings `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memory.Learning
	for rows.Next() {
		l, err := scanLearning(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func upsertLearning(ctx context.Context, q queryer, l memory.Learning) error {
	if stale, err := staleRow(ctx, q, "mem_learnings", l.ID, l.UpdatedAt); err != nil || stale {
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO mem_learnings (`+learningCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET repo=excluded.repo, text=excluded.text, files=excluded.files,
		feature_id=excluded.feature_id, hash=excluded.hash, seen=MAX(mem_learnings.seen, excluded.seen),
		last_seen_at=MAX(mem_learnings.last_seen_at, excluded.last_seen_at),
		obsolete_at=excluded.obsolete_at, promoted_to=excluded.promoted_to, created_at=excluded.created_at,
		updated_at=excluded.updated_at, deleted_at=excluded.deleted_at, machine_id=excluded.machine_id`,
		l.ID, l.Short, l.Repo, l.Text, encodeStrings(l.Files), l.FeatureID, l.Hash, l.Seen, l.LastSeenAt,
		l.ObsoleteAt, l.PromotedTo, l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.Machine)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM mem_learning_files WHERE learning_id=?`, l.ID); err != nil {
		return err
	}
	for _, p := range cleanPaths(l.Files) {
		if _, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO mem_learning_files (learning_id, repo, path) VALUES (?,?,?)`,
			l.ID, l.Repo, p); err != nil {
			return err
		}
	}
	return nil
}

// AddLearning stores a learning, or, when the repo already has a live one with the same hash
// (text and files), counts it as seen once more instead of adding a row.
func (s *Store) AddLearning(ctx context.Context, l memory.Learning) (memory.Learning, error) {
	if strings.TrimSpace(l.Text) == "" || strings.TrimSpace(l.Repo) == "" {
		return memory.Learning{}, errors.New("un aprendizaje necesita un repo y un texto")
	}
	l.Files = cleanPaths(l.Files)
	l.Hash = memory.LearningHash(l.Text, l.Files)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Learning{}, err
	}
	defer tx.Rollback()
	now := s.nowMs()
	found, err := queryLearnings(ctx, tx, `WHERE repo=? AND hash=? AND deleted_at=0`, l.Repo, l.Hash)
	if err != nil {
		return memory.Learning{}, err
	}
	if len(found) > 0 && found[0].PromotedTo != "" {
		// already a rule: nothing to count, and the learning is not listed any more
		var short string
		if err := tx.QueryRowContext(ctx, `SELECT short FROM mem_rules WHERE id=?`, found[0].PromotedTo).Scan(&short); err != nil {
			short = found[0].PromotedTo
		}
		return found[0], &memory.AlreadyRuleError{Learning: found[0].Short, Rule: short}
	}
	if len(found) > 0 && found[0].ObsoleteAt != 0 {
		// an obsolete learning that comes back is a fresh one: retire the old row so the hash is free
		if _, err := tx.ExecContext(ctx, `UPDATE mem_learnings SET deleted_at=?, updated_at=? WHERE id=?`,
			now, now, found[0].ID); err != nil {
			return memory.Learning{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mem_learning_files WHERE learning_id=?`, found[0].ID); err != nil {
			return memory.Learning{}, err
		}
		found = nil
	}
	if len(found) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE mem_learnings SET seen=seen+1, last_seen_at=? WHERE id=?`,
			now, found[0].ID); err != nil {
			return memory.Learning{}, err
		}
		got, err := queryLearnings(ctx, tx, `WHERE id=?`, found[0].ID)
		if err != nil || len(got) == 0 {
			return memory.Learning{}, errors.Join(err, memory.ErrNotFound)
		}
		return got[0], tx.Commit()
	}
	l.ID = newULID(s.now(), rand.Reader)
	l.Machine = s.machineID
	l.CreatedAt, l.UpdatedAt, l.LastSeenAt, l.Seen, l.DeletedAt = now, now, now, 1, 0
	if l.Short, err = nextShort(ctx, tx, KindLearning, "A"); err != nil {
		return memory.Learning{}, err
	}
	if err := upsertLearning(ctx, tx, l); err != nil {
		return memory.Learning{}, err
	}
	return l, tx.Commit()
}

// Learnings lists the live learnings of a repo that are neither promoted nor obsolete,
// the most seen first.
func (s *Store) Learnings(ctx context.Context, repo string) ([]memory.Learning, error) {
	return queryLearnings(ctx, s.db, `WHERE repo=? AND deleted_at=0 AND promoted_to='' AND obsolete_at=0
		ORDER BY seen DESC, last_seen_at DESC, id`, repo)
}

// EditLearning changes the text or files of a live, unpromoted learning; its hash is recomputed
// and must not clash with another live learning of the repo.
func (s *Store) EditLearning(ctx context.Context, ref string, e memory.LearningEdit) (memory.Learning, error) {
	if e.Empty() {
		return memory.Learning{}, errors.New("no hay nada para cambiar: pasá --text o --files")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Learning{}, err
	}
	defer tx.Rollback()
	id, err := resolveRef(ctx, tx, KindLearning, ref)
	if err != nil {
		return memory.Learning{}, err
	}
	ls, err := queryLearnings(ctx, tx, `WHERE id=?`, id)
	if err != nil || len(ls) == 0 {
		return memory.Learning{}, errors.Join(err, memory.ErrNotFound)
	}
	l := ls[0]
	if l.PromotedTo != "" {
		var short string
		if err := tx.QueryRowContext(ctx, `SELECT short FROM mem_rules WHERE id=?`, l.PromotedTo).Scan(&short); err != nil {
			short = l.PromotedTo
		}
		return memory.Learning{}, fmt.Errorf("%s ya es la regla %s: editá la regla", l.Short, short)
	}
	if e.Text != nil {
		l.Text = *e.Text
	}
	if e.Files != nil {
		l.Files = *e.Files
	}
	l.Files = cleanPaths(l.Files)
	if strings.TrimSpace(l.Text) == "" {
		return memory.Learning{}, errors.New("un aprendizaje necesita un texto")
	}
	l.Hash = memory.LearningHash(l.Text, l.Files)
	var other string
	err = tx.QueryRowContext(ctx, `SELECT short FROM mem_learnings WHERE repo=? AND hash=? AND deleted_at=0 AND id<>?`,
		l.Repo, l.Hash, l.ID).Scan(&other)
	if err == nil {
		return memory.Learning{}, fmt.Errorf("mismo texto y archivos que %s", other)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return memory.Learning{}, err
	}
	l.UpdatedAt = s.nowMs()
	l.Machine = s.machineID
	if err := upsertLearning(ctx, tx, l); err != nil {
		return memory.Learning{}, err
	}
	return l, tx.Commit()
}
