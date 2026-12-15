package review

import (
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// Tier is the review depth: quick or full.
type Tier string

const (
	TierQuick Tier = "quick"
	TierFull  Tier = "full"
)

// Reason is one fact behind the decision. Code says what kind; Item (1..6), Lens and Path say where.
type Reason struct {
	Code string `json:"code"`
	Item int    `json:"item,omitempty"`
	Lens string `json:"lens,omitempty"`
	Path string `json:"path,omitempty"`
	Why  string `json:"why,omitempty"`
}

// Assessment is the decision: the tier is derived only from the reasons (see TierOf).
type Assessment struct {
	Tier    Tier        `json:"tier"`
	Risk    domain.Risk `json:"risk"`
	Reasons []Reason    `json:"reasons"`
}

// quickCodes are the only reasons that let a review stay quick; any other code (or none) is full.
var quickCodes = map[string]bool{"no_risk_items": true, "visual": true}

// TierOf derives the tier from the reasons. It fails closed: no reasons, or any code that is not a
// quick one, gives full.
func TierOf(reasons []Reason) Tier {
	if len(reasons) == 0 {
		return TierFull
	}
	for _, r := range reasons {
		if !quickCodes[r.Code] {
			return TierFull
		}
	}
	return TierQuick
}

var operationalDirs = map[string]bool{
	"agents": true, "commands": true, "skills": true, "prompts": true, "lenses": true,
	"hooks": true, "internal": true, "cmd": true, ".claude": true, ".github": true,
}

func isActiveDoc(p string) bool {
	p = path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if !strings.HasSuffix(strings.ToLower(p), ".md") {
		return false
	}
	if strings.EqualFold(path.Base(p), "CLAUDE.md") {
		return true
	}
	segs := strings.Split(p, "/")
	for _, s := range segs[:len(segs)-1] {
		if operationalDirs[strings.ToLower(s)] {
			return true
		}
	}
	return false
}

// ClassifyFile returns the fail-closed reasons one file raises: unread, empty (not deleted), binary
// (NUL or invalid UTF-8) and active_doc (.md in operational paths).
func ClassifyFile(f File) []Reason {
	var out []Reason
	switch {
	case f.Unread:
		out = append(out, Reason{Code: "unread", Path: f.Path, Why: "contenido no leído"})
	case f.Deleted:
	case f.Content == "":
		out = append(out, Reason{Code: "empty_content", Path: f.Path, Why: "contenido vacío"})
	case strings.IndexByte(f.Content, 0) >= 0 || !utf8.ValidString(f.Content):
		out = append(out, Reason{Code: "binary_content", Path: f.Path, Why: "contenido binario"})
	}
	if isActiveDoc(f.Path) {
		out = append(out, Reason{Code: "active_doc", Path: f.Path, Why: "documento operativo"})
	}
	return out
}

// Assess decides the review tier from risk only: the declared items, the paths that raised them, the
// risk lenses and the planned risk. It never counts files or lines. Anything it cannot verify is full.
func Assess(planned domain.Risk, decl domain.RiskDecl, files []File, sel []Selected, diffOK bool) Assessment {
	var rs []Reason
	risk := planned
	closed := false

	if rank(planned) >= 1 {
		rs = append(rs, Reason{Code: "plan_risk", Why: "riesgo del lote " + string(planned)})
	}
	if !decl.Declared {
		rs = append(rs, Reason{Code: "risk_undeclared", Why: "el implementer no declaró riesgo"})
		closed = true
	}
	for _, it := range decl.Items {
		if decl.Visual && it.N == 6 {
			rs = append(rs, Reason{Code: "visual", Item: 6, Why: it.Why})
			continue
		}
		r := Reason{Code: "risk_item", Item: it.N, Why: it.Why}
		if it.Raised {
			r.Path = it.Why
		}
		rs = append(rs, r)
		closed = true
	}
	for _, s := range sel {
		lr := lensRisk(s.Lens.Name)
		if rank(lr) < 1 {
			continue
		}
		risk = Max(risk, lr)
		if len(s.Files) == 0 {
			rs = append(rs, Reason{Code: "lens", Lens: s.Lens.Name, Why: "lente de riesgo " + s.Lens.Name})
		}
		for _, f := range s.Files {
			rs = append(rs, Reason{Code: "lens", Lens: s.Lens.Name, Path: f, Why: "lente de riesgo " + s.Lens.Name})
		}
	}
	if !diffOK {
		rs = append(rs, Reason{Code: "diff_unavailable", Why: "diff no disponible"})
		closed = true
	}
	for _, f := range files {
		if c := ClassifyFile(f); len(c) > 0 {
			rs = append(rs, c...)
			closed = true
		}
	}

	rs = dedupe(rs)
	if len(rs) == 0 {
		rs = []Reason{{Code: "no_risk_items", Why: "sin ítems de riesgo"}}
	}
	if closed || TierOf(rs) == TierFull {
		risk = Max(risk, domain.RiskMedium)
	}
	return Assessment{Tier: TierOf(rs), Risk: risk, Reasons: rs}
}

func dedupe(rs []Reason) []Reason {
	seen := map[Reason]bool{}
	var out []Reason
	for _, r := range rs {
		k := Reason{Code: r.Code, Item: r.Item, Lens: r.Lens, Path: r.Path}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Item != b.Item {
			return a.Item < b.Item
		}
		if a.Lens != b.Lens {
			return a.Lens < b.Lens
		}
		return a.Path < b.Path
	})
	return out
}
