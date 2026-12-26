package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// Kinds accepted by Resolve.
const (
	KindRule     = "rule"
	KindLearning = "learning"
	KindNote     = "note"
)

var kindInfo = map[string]struct{ table, letter string }{
	KindRule:     {"mem_rules", "KG"},
	KindLearning: {"mem_learnings", "A"},
	KindNote:     {"mem_notes", "N"},
}

// queryer is what *sql.DB and *sql.Tx share.
type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type scanner interface{ Scan(...any) error }

func (s *Store) nowMs() int64 { return s.now().UTC().UnixMilli() }

func encodeStrings(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func decodeStrings(s string) []string {
	var v []string
	if s == "" || s == "[]" {
		return nil
	}
	_ = json.Unmarshal([]byte(s), &v)
	return v
}

func cleanPaths(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if c := memory.CleanPath(p); c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// nextShort returns the next free alias ("K4") of a table; it runs inside the write
// transaction (_txlock=immediate), so no other writer can take it first.
func nextShort(ctx context.Context, q queryer, kind, letter string) (string, error) {
	k := kindInfo[kind]
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(CAST(SUBSTR(short, 2) AS INTEGER)), 0) + 1 FROM `+k.table+` WHERE SUBSTR(short, 1, 1)=?`,
		letter).Scan(&n)
	return fmt.Sprintf("%s%d", letter, n), err
}

// shortLetter is the alias letter a row gets: rules K (repo) or G (global), learnings A, notes N.
func shortLetter(kind, repo string) string {
	if kind == KindRule {
		return string(memory.RuleLetter(repo))
	}
	return kindInfo[kind].letter
}

// shortFor keeps the incoming alias unless it is empty, flagged, of another letter or already taken.
func shortFor(ctx context.Context, q queryer, kind, repo, want string, reassign bool) (string, error) {
	letter := shortLetter(kind, repo)
	if want != "" && !reassign && strings.HasPrefix(want, letter) {
		var one int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM `+kindInfo[kind].table+` WHERE short=?`, want).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return want, nil
		}
		if err != nil {
			return "", err
		}
	}
	return nextShort(ctx, q, kind, letter)
}

func isShortRef(ref string) bool {
	if len(ref) < 2 || !strings.ContainsRune("KANG", rune(ref[0])) {
		return false
	}
	for _, c := range ref[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Resolve turns a reference (K3, A7, N2, a ULID or a unique ULID prefix) into the ULID of a
// live row of the kind.
func (s *Store) Resolve(ctx context.Context, kind, ref string) (string, error) {
	return resolveRef(ctx, s.db, kind, ref)
}

func resolveRef(ctx context.Context, q queryer, kind, ref string) (string, error) {
	return resolveRefState(ctx, q, kind, ref, false)
}

// resolveRefDeleted is resolveRef over the deleted rows only (for restore).
func resolveRefDeleted(ctx context.Context, q queryer, kind, ref string) (string, error) {
	return resolveRefState(ctx, q, kind, ref, true)
}

func resolveRefState(ctx context.Context, q queryer, kind, ref string, deleted bool) (string, error) {
	state := "deleted_at=0"
	if deleted {
		state = "deleted_at<>0"
	}
	k, ok := kindInfo[kind]
	if !ok {
		return "", fmt.Errorf("tipo de memoria desconocido: %q", kind)
	}
	ref = strings.ToUpper(strings.TrimSpace(ref))
	notFound := fmt.Errorf("%w: %s", memory.ErrNotFound, ref)
	if ref == "" {
		return "", notFound
	}
	var rows *sql.Rows
	var err error
	if isShortRef(ref) {
		if !strings.Contains(k.letter, ref[:1]) {
			return "", notFound
		}
		rows, err = q.QueryContext(ctx, `SELECT id FROM `+k.table+` WHERE short=? AND `+state, ref)
	} else {
		for _, c := range ref {
			if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z') {
				return "", notFound
			}
		}
		rows, err = q.QueryContext(ctx, `SELECT id FROM `+k.table+` WHERE id LIKE ? AND `+state+` LIMIT 2`, ref+"%")
	}
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(ids) {
	case 0:
		return "", notFound
	case 1:
		return ids[0], nil
	}
	return "", fmt.Errorf("%w: %s", memory.ErrAmbiguous, ref)
}

// staleRow reports whether the table already holds id with a newer updated_at: an import decided
// on an older snapshot must not overwrite it (the check runs inside the write transaction).
func staleRow(ctx context.Context, q queryer, table, id string, updatedAt int64) (bool, error) {
	var cur int64
	err := q.QueryRowContext(ctx, `SELECT updated_at FROM `+table+` WHERE id=?`, id).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return cur > updatedAt, err
}

// memoryKindOf finds which table a reference belongs to: the letter decides (K/G rule, A learning);
// a ULID or prefix is looked up in rules, then learnings.
func memoryKindOf(ctx context.Context, q queryer, ref string, deleted bool) (kind, id string, err error) {
	find := resolveRef
	if deleted {
		find = resolveRefDeleted
	}
	up := strings.ToUpper(strings.TrimSpace(ref))
	if isShortRef(up) {
		switch up[0] {
		case 'K', 'G':
			kind = KindRule
		case 'A':
			kind = KindLearning
		default:
			return "", "", errors.New("las notas se cierran con nxy note done")
		}
		id, err = find(ctx, q, kind, up)
		return kind, id, err
	}
	rid, rerr := find(ctx, q, KindRule, up)
	lid, lerr := find(ctx, q, KindLearning, up)
	switch {
	case rerr == nil && lerr == nil:
		return "", "", fmt.Errorf("%w: %s", memory.ErrAmbiguous, up)
	case rerr == nil:
		return KindRule, rid, nil
	case lerr == nil:
		return KindLearning, lid, nil
	case errors.Is(rerr, memory.ErrAmbiguous):
		return "", "", rerr
	case errors.Is(lerr, memory.ErrAmbiguous):
		return "", "", lerr
	}
	return "", "", rerr
}

// MemoryKind tells whether a live reference (alias, ULID or prefix) is a "rule" or a "learning".
func (s *Store) MemoryKind(ctx context.Context, ref string) (string, error) {
	kind, _, err := memoryKindOf(ctx, s.db, ref, false)
	return kind, err
}

// DeleteMemory soft-deletes a live rule or learning and returns its alias. The alias is never
// reused and the deletion travels in export/import.
func (s *Store) DeleteMemory(ctx context.Context, ref string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	kind, id, err := memoryKindOf(ctx, tx, ref, false)
	if err != nil {
		return "", err
	}
	now := s.nowMs()
	var short string
	if kind == KindRule {
		if err := tx.QueryRowContext(ctx, `SELECT short FROM mem_rules WHERE id=?`, id).Scan(&short); err != nil {
			return "", err
		}
		_, err = tx.ExecContext(ctx, `UPDATE mem_rules SET deleted_at=?, updated_at=?, machine_id=? WHERE id=? AND deleted_at=0`,
			now, now, s.machineID, id)
	} else {
		if err := tx.QueryRowContext(ctx, `SELECT short FROM mem_learnings WHERE id=?`, id).Scan(&short); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE mem_learnings SET deleted_at=?, updated_at=?, machine_id=? WHERE id=? AND deleted_at=0`,
			now, now, s.machineID, id); err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM mem_learning_files WHERE learning_id=?`, id)
		}
	}
	if err != nil {
		return "", err
	}
	return short, tx.Commit()
}

// KeepMemory marks a live rule or learning as kept: nxy stops proposing to delete or promote it.
// It does not touch updated_at, so it never travels in export/import. Returns the alias.
func (s *Store) KeepMemory(ctx context.Context, ref string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	kind, id, err := memoryKindOf(ctx, tx, ref, false)
	if err != nil {
		return "", err
	}
	table := "mem_learnings"
	if kind == KindRule {
		table = "mem_rules"
	}
	var short string
	if err := tx.QueryRowContext(ctx, `SELECT short FROM `+table+` WHERE id=?`, id).Scan(&short); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET kept_at=? WHERE id=?`, s.nowMs(), id); err != nil {
		return "", err
	}
	return short, tx.Commit()
}

// RestoreMemory brings a deleted rule or learning back under the same alias.
func (s *Store) RestoreMemory(ctx context.Context, ref string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	kind, id, err := memoryKindOf(ctx, tx, ref, true)
	if err != nil {
		return "", err
	}
	now := s.nowMs()
	var short string
	if kind == KindRule {
		rs, err := queryRules(ctx, tx, `WHERE id=?`, id)
		if err != nil || len(rs) == 0 {
			return "", errors.Join(err, memory.ErrNotFound)
		}
		r := rs[0]
		if r.Question == "(deleted)" {
			r.Question = ""
		}
		if err := memory.ValidateRule(r); err != nil {
			return "", err
		}
		r.DeletedAt, r.UpdatedAt, r.Machine = 0, now, s.machineID
		if err := upsertRule(ctx, tx, r); err != nil {
			return "", err
		}
		short = r.Short
	} else {
		ls, err := queryLearnings(ctx, tx, `WHERE id=?`, id)
		if err != nil || len(ls) == 0 {
			return "", errors.Join(err, memory.ErrNotFound)
		}
		l := ls[0]
		var other string
		err = tx.QueryRowContext(ctx, `SELECT short FROM mem_learnings WHERE repo=? AND hash=? AND deleted_at=0 AND id<>?`,
			l.Repo, l.Hash, l.ID).Scan(&other)
		if err == nil {
			return "", fmt.Errorf("%s tiene el mismo aprendizaje: editalo o borralo primero", other)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		l.DeletedAt, l.UpdatedAt, l.Machine = 0, now, s.machineID
		if err := upsertLearning(ctx, tx, l); err != nil {
			return "", err
		}
		short = l.Short
	}
	return short, tx.Commit()
}

// Related returns the closed features and the open learnings of a repo that touched any of
// the paths (relative to the repo root; a directory matches the files under it).
func (s *Store) Related(ctx context.Context, repo string, paths []string) ([]memory.ClosedFeature, []memory.Learning, error) {
	match := func(stored string) bool {
		for _, p := range paths {
			if memory.PathMatches(stored, p) {
				return true
			}
		}
		return false
	}
	collect := func(query string) ([]string, error) {
		rows, err := s.db.QueryContext(ctx, query, repo)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		seen := map[string]bool{}
		var ids []string
		for rows.Next() {
			var id, p string
			if err := rows.Scan(&id, &p); err != nil {
				return nil, err
			}
			if !seen[id] && match(p) {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		return ids, rows.Err()
	}
	fids, err := collect(`SELECT f.feature_id, f.path FROM mem_feature_files f JOIN mem_features m ON m.id=f.feature_id
		WHERE f.repo=? AND m.deleted_at=0`)
	if err != nil {
		return nil, nil, err
	}
	lids, err := collect(`SELECT f.learning_id, f.path FROM mem_learning_files f JOIN mem_learnings m ON m.id=f.learning_id
		WHERE f.repo=? AND m.deleted_at=0 AND m.promoted_to='' AND m.obsolete_at=0`)
	if err != nil {
		return nil, nil, err
	}
	var feats []memory.ClosedFeature
	for _, id := range fids {
		got, err := loadFeatures(ctx, s.db, `WHERE id=?`, id)
		if err != nil {
			return nil, nil, err
		}
		feats = append(feats, got...)
	}
	sort.SliceStable(feats, func(i, j int) bool {
		if feats[i].UpdatedAt != feats[j].UpdatedAt {
			return feats[i].UpdatedAt > feats[j].UpdatedAt
		}
		return feats[i].ID < feats[j].ID
	})
	var learns []memory.Learning
	for _, id := range lids {
		got, err := queryLearnings(ctx, s.db, `WHERE id=?`, id)
		if err != nil {
			return nil, nil, err
		}
		learns = append(learns, got...)
	}
	sort.SliceStable(learns, func(i, j int) bool {
		if learns[i].Seen != learns[j].Seen {
			return learns[i].Seen > learns[j].Seen
		}
		return learns[i].ID < learns[j].ID
	})
	return feats, learns, nil
}

// Search runs a full-text query over rules, learnings and closed features, best match first. It
// looks at one repo unless all is set.
func (s *Store) Search(ctx context.Context, repo string, all bool, q string, limit int) ([]memory.Hit, error) {
	fts := memory.FTSQuery(q)
	if fts == "" {
		return nil, nil
	}
	if limit <= 0 || limit > memory.SearchLimit {
		limit = memory.SearchLimit
	}
	allFlag := 0
	if all {
		allFlag = 1
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT mem_fts.kind, mem_fts.row_id, mem_fts.repo,
		  CASE mem_fts.kind WHEN 'rule' THEN r.text WHEN 'learning' THEN l.text ELSE f.title END,
		  COALESCE(r.short, l.short, '')
		FROM mem_fts
		LEFT JOIN mem_rules r ON mem_fts.kind='rule' AND r.id=mem_fts.row_id
		LEFT JOIN mem_learnings l ON mem_fts.kind='learning' AND l.id=mem_fts.row_id
		LEFT JOIN mem_features f ON mem_fts.kind='feature' AND f.id=mem_fts.row_id
		WHERE mem_fts MATCH ?
		  AND (mem_fts.kind <> 'rule' OR NOT EXISTS
		       (SELECT 1 FROM mem_rules n WHERE n.supersedes=r.id AND n.deleted_at=0))
		  AND (mem_fts.kind <> 'learning' OR (l.promoted_to='' AND l.obsolete_at=0))
		  AND (? = 1 OR mem_fts.repo = ? OR (mem_fts.repo = '' AND mem_fts.kind IN ('rule','learning')) OR (mem_fts.kind='feature' AND EXISTS
		       (SELECT 1 FROM mem_feature_repos fr WHERE fr.feature_id=mem_fts.row_id AND fr.repo=?)))
		ORDER BY bm25(mem_fts), mem_fts.row_id
		LIMIT ?`, fts, allFlag, repo, repo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memory.Hit
	for rows.Next() {
		var h memory.Hit
		if err := rows.Scan(&h.Kind, &h.ID, &h.Repo, &h.Text, &h.Short); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
