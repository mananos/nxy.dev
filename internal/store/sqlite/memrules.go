package sqlite

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// ---- rules ----

const ruleCols = `id, short, repo, text, question, origin, feature_id, paths, supersedes, deliveries, citations, last_cited_at, created_at, updated_at, deleted_at, machine_id, roles`

func scanRule(sc scanner) (memory.Rule, error) {
	var r memory.Rule
	var paths, roles string
	err := sc.Scan(&r.ID, &r.Short, &r.Repo, &r.Text, &r.Question, &r.Origin, &r.FeatureID, &paths, &r.Supersedes,
		&r.Deliveries, &r.Citations, &r.LastCitedAt, &r.CreatedAt, &r.UpdatedAt, &r.DeletedAt, &r.Machine, &roles, &r.KeptAt)
	r.Paths = decodeStrings(paths)
	r.Roles = decodeStrings(roles)
	return r, err
}

func queryRules(ctx context.Context, q queryer, where string, args ...any) ([]memory.Rule, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+ruleCols+`, kept_at FROM mem_rules `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memory.Rule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// upsertRule writes r as given; an existing row keeps its short alias.
func upsertRule(ctx context.Context, q queryer, r memory.Rule) error {
	if stale, err := staleRow(ctx, q, "mem_rules", r.ID, r.UpdatedAt); err != nil || stale {
		return err
	}
	question := r.Question
	if strings.TrimSpace(question) == "" && r.Deleted() {
		question = "(deleted)" // a tombstone may come without it; the table still requires one
	}
	_, err := q.ExecContext(ctx, `INSERT INTO mem_rules (`+ruleCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET repo=excluded.repo, text=excluded.text, question=excluded.question, roles=excluded.roles,
		origin=excluded.origin, feature_id=excluded.feature_id, paths=excluded.paths, supersedes=excluded.supersedes,
		deliveries=MAX(mem_rules.deliveries, excluded.deliveries), citations=MAX(mem_rules.citations, excluded.citations),
		last_cited_at=MAX(mem_rules.last_cited_at, excluded.last_cited_at),
		created_at=excluded.created_at, updated_at=excluded.updated_at, deleted_at=excluded.deleted_at,
		machine_id=excluded.machine_id`,
		r.ID, r.Short, r.Repo, r.Text, question, r.Origin, r.FeatureID, encodeStrings(r.Paths), r.Supersedes,
		r.Deliveries, r.Citations, r.LastCitedAt, r.CreatedAt, r.UpdatedAt, r.DeletedAt, r.Machine, encodeStrings(r.Roles))
	return err
}

// AddRule stores a new rule of a repo. Supersedes may be a reference (K3) or a ULID.
func (s *Store) AddRule(ctx context.Context, r memory.Rule) (memory.Rule, error) {
	if strings.TrimSpace(r.Repo) == "" {
		return memory.Rule{}, errors.New("una regla necesita un repo")
	}
	return s.addRule(ctx, r, "K")
}

// AddGlobalRule stores a new global rule (G<n>, empty repo). Supersedes must be another G.
func (s *Store) AddGlobalRule(ctx context.Context, r memory.Rule) (memory.Rule, error) {
	r.Repo = memory.GlobalRepo
	r.Roles = memory.CleanRoles(r.Roles)
	return s.addRule(ctx, r, "G")
}

func (s *Store) addRule(ctx context.Context, r memory.Rule, letter string) (memory.Rule, error) {
	if err := memory.ValidateRule(r); err != nil {
		return memory.Rule{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Rule{}, err
	}
	defer tx.Rollback()
	if r.Supersedes != "" {
		if r.Supersedes, err = resolveRef(ctx, tx, KindRule, r.Supersedes); err != nil {
			return memory.Rule{}, err
		}
		old, err := queryRules(ctx, tx, `WHERE id=?`, r.Supersedes)
		if err != nil || len(old) == 0 {
			return memory.Rule{}, errors.Join(err, memory.ErrNotFound)
		}
		if !strings.HasPrefix(old[0].Short, letter) {
			return memory.Rule{}, fmt.Errorf("%s no puede reemplazar a %s: una regla %s sólo reemplaza a una regla %s",
				letter, old[0].Short, letter, letter)
		}
	}
	t := s.now()
	r.ID = newULID(t, rand.Reader)
	r.Machine = s.machineID
	r.CreatedAt, r.UpdatedAt, r.DeletedAt = t.UTC().UnixMilli(), t.UTC().UnixMilli(), 0
	if r.Short, err = nextShort(ctx, tx, KindRule, letter); err != nil {
		return memory.Rule{}, err
	}
	if err := upsertRule(ctx, tx, r); err != nil {
		return memory.Rule{}, err
	}
	return r, tx.Commit()
}

// GlobalRules lists the live global rules.
func (s *Store) GlobalRules(ctx context.Context) ([]memory.Rule, error) {
	return s.Rules(ctx, memory.GlobalRepo)
}

// Rules lists the live rules of a repo that no live rule supersedes.
func (s *Store) Rules(ctx context.Context, repo string) ([]memory.Rule, error) {
	return queryRules(ctx, s.db, `WHERE repo=? AND deleted_at=0
		AND NOT EXISTS (SELECT 1 FROM mem_rules n WHERE n.supersedes=mem_rules.id AND n.deleted_at=0)
		ORDER BY created_at, CAST(SUBSTR(short, 2) AS INTEGER)`, repo)
}

// Promote turns a learning into a rule (origin manual) and marks the learning as promoted,
// in one transaction.
func (s *Store) Promote(ctx context.Context, ref, question string, paths []string) (memory.Rule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Rule{}, err
	}
	defer tx.Rollback()
	id, err := resolveRef(ctx, tx, KindLearning, ref)
	if err != nil {
		return memory.Rule{}, err
	}
	ls, err := queryLearnings(ctx, tx, `WHERE id=?`, id)
	if err != nil || len(ls) == 0 {
		return memory.Rule{}, errors.Join(err, memory.ErrNotFound)
	}
	l := ls[0]
	// a global learning (empty repo) becomes a G rule, a repo learning a K rule
	if l.PromotedTo != "" {
		return memory.Rule{}, fmt.Errorf("%s ya es una regla", l.Short)
	}
	t := s.now()
	r := memory.Rule{
		Meta: memory.Meta{ID: newULID(t, rand.Reader), Machine: s.machineID,
			CreatedAt: t.UTC().UnixMilli(), UpdatedAt: t.UTC().UnixMilli()},
		Repo: l.Repo, Text: l.Text, Question: question, Origin: memory.OriginManual,
		FeatureID: l.FeatureID, Paths: paths,
	}
	if err := memory.ValidateRule(r); err != nil {
		return memory.Rule{}, err
	}
	if r.Short, err = nextShort(ctx, tx, KindRule, string(memory.RuleLetter(r.Repo))); err != nil {
		return memory.Rule{}, err
	}
	if err := upsertRule(ctx, tx, r); err != nil {
		return memory.Rule{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE mem_learnings SET promoted_to=?, updated_at=? WHERE id=?`,
		r.ID, r.UpdatedAt, l.ID); err != nil {
		return memory.Rule{}, err
	}
	return r, tx.Commit()
}

// EditRule changes the text, question, paths or roles of a live rule. The row keeps its ID, alias
// and counters; updated_at moves so the edit travels in export/import.
func (s *Store) EditRule(ctx context.Context, ref string, e memory.RuleEdit) (memory.Rule, error) {
	if e.Empty() {
		return memory.Rule{}, errors.New("no hay nada para cambiar: pasá --text, --question, --paths o --roles")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return memory.Rule{}, err
	}
	defer tx.Rollback()
	id, err := resolveRef(ctx, tx, KindRule, ref)
	if err != nil {
		return memory.Rule{}, err
	}
	rs, err := queryRules(ctx, tx, `WHERE id=?`, id)
	if err != nil || len(rs) == 0 {
		return memory.Rule{}, errors.Join(err, memory.ErrNotFound)
	}
	r := rs[0]
	if e.Roles != nil && r.Repo != memory.GlobalRepo {
		return memory.Rule{}, errors.New("--roles sólo se aplica a reglas globales (G<n>)")
	}
	if e.Text != nil {
		r.Text = *e.Text
	}
	if e.Question != nil {
		r.Question = *e.Question
	}
	if e.Paths != nil {
		r.Paths = cleanPaths(*e.Paths)
	}
	if e.Roles != nil {
		r.Roles = memory.CleanRoles(*e.Roles)
	}
	if err := memory.ValidateRule(r); err != nil {
		return memory.Rule{}, err
	}
	r.UpdatedAt = s.nowMs()
	r.Machine = s.machineID
	if err := upsertRule(ctx, tx, r); err != nil {
		return memory.Rule{}, err
	}
	return r, tx.Commit()
}
