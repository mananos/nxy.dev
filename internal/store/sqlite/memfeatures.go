package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// ---- closed features ----

func loadFeatures(ctx context.Context, q queryer, where string, args ...any) ([]memory.ClosedFeature, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, title, decisions, findings, created_at, updated_at, deleted_at, machine_id
		FROM mem_features `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []memory.ClosedFeature
	for rows.Next() {
		var f memory.ClosedFeature
		var dec, fin string
		if err := rows.Scan(&f.ID, &f.Title, &dec, &fin, &f.CreatedAt, &f.UpdatedAt, &f.DeletedAt, &f.Machine); err != nil {
			rows.Close()
			return nil, err
		}
		f.Decisions, f.Findings = decodeStrings(dec), decodeStrings(fin)
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		r, err := q.QueryContext(ctx, `SELECT repo FROM mem_feature_repos WHERE feature_id=? ORDER BY repo`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			var repo string
			if err := r.Scan(&repo); err != nil {
				r.Close()
				return nil, err
			}
			out[i].Repos = append(out[i].Repos, repo)
		}
		r.Close()
		fr, err := q.QueryContext(ctx, `SELECT repo, path FROM mem_feature_files WHERE feature_id=? ORDER BY repo, path`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for fr.Next() {
			var f memory.FileRef
			if err := fr.Scan(&f.Repo, &f.Path); err != nil {
				fr.Close()
				return nil, err
			}
			out[i].Files = append(out[i].Files, f)
		}
		fr.Close()
	}
	return out, nil
}

func upsertFeature(ctx context.Context, q queryer, f memory.ClosedFeature) error {
	if stale, err := staleRow(ctx, q, "mem_features", f.ID, f.UpdatedAt); err != nil || stale {
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO mem_features (id, title, decisions, findings, created_at, updated_at, deleted_at, machine_id)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, decisions=excluded.decisions, findings=excluded.findings,
		created_at=excluded.created_at, updated_at=excluded.updated_at, deleted_at=excluded.deleted_at, machine_id=excluded.machine_id`,
		f.ID, f.Title, encodeStrings(f.Decisions), encodeStrings(f.Findings), f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Machine)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM mem_feature_repos WHERE feature_id=?`, f.ID); err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM mem_feature_files WHERE feature_id=?`, f.ID); err != nil {
		return err
	}
	repos := map[string]bool{}
	for _, r := range f.Repos {
		repos[r] = true
	}
	for _, fr := range f.Files {
		repos[fr.Repo] = true
		if p := memory.CleanPath(fr.Path); p != "" {
			if _, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO mem_feature_files (feature_id, repo, path) VALUES (?,?,?)`,
				f.ID, fr.Repo, p); err != nil {
				return err
			}
		}
	}
	for r := range repos {
		if _, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO mem_feature_repos (feature_id, repo) VALUES (?,?)`, f.ID, r); err != nil {
			return err
		}
	}
	return nil
}

// SaveClosedFeature stores what is kept of a closed feature. An empty ID gets a fresh ULID; an
// existing ID is updated in place (the feature id of the v2 flow can be used as is).
func (s *Store) SaveClosedFeature(ctx context.Context, f memory.ClosedFeature) (memory.ClosedFeature, error) {
	if strings.TrimSpace(f.Title) == "" {
		return memory.ClosedFeature{}, errors.New("una feature cerrada necesita un título")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.ClosedFeature{}, err
	}
	defer tx.Rollback()
	t := s.now()
	now := t.UTC().UnixMilli()
	if f.ID == "" {
		f.ID = newULID(t, rand.Reader)
	}
	f.CreatedAt = now
	var created int64
	if err := tx.QueryRowContext(ctx, `SELECT created_at FROM mem_features WHERE id=?`, f.ID).Scan(&created); err == nil {
		f.CreatedAt = created
	} else if !errors.Is(err, sql.ErrNoRows) {
		return memory.ClosedFeature{}, err
	}
	f.UpdatedAt, f.DeletedAt, f.Machine = now, 0, s.machineID
	for i := range f.Files {
		f.Files[i].Path = memory.CleanPath(f.Files[i].Path)
	}
	if err := upsertFeature(ctx, tx, f); err != nil {
		return memory.ClosedFeature{}, err
	}
	got, err := loadFeatures(ctx, tx, `WHERE id=?`, f.ID)
	if err != nil || len(got) == 0 {
		return memory.ClosedFeature{}, errors.Join(err, memory.ErrNotFound)
	}
	return got[0], tx.Commit()
}

// ClosedFeatures lists the live closed features of a repo, newest created first, with only the
// files of that repo. A limit of 0 or less means all.
func (s *Store) ClosedFeatures(ctx context.Context, repo string, limit int) ([]memory.ClosedFeature, error) {
	if limit <= 0 {
		limit = -1
	}
	got, err := loadFeatures(ctx, s.db, `WHERE deleted_at=0 AND id IN (SELECT feature_id FROM mem_feature_repos WHERE repo=?)
		ORDER BY created_at DESC, id DESC LIMIT ?`, repo, limit)
	if err != nil {
		return nil, err
	}
	for i := range got {
		var own []memory.FileRef
		for _, f := range got[i].Files {
			if f.Repo == repo {
				own = append(own, f)
			}
		}
		got[i].Files = own
	}
	return got, nil
}
