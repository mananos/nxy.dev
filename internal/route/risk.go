// Package route holds the two axes that pick the path of a feature: size (small or large) and risk.
package route

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// RiskFormat is the declaration the model writes when it finishes.
const RiskFormat = `"Risk: none" o "Risk: item N (motivo)" con N de 1 a 6 (varios separados con ;)`

var itemRe = regexp.MustCompile(`^(?i:item)\s+(\d+)\s*\((.+)\)$`)

// ParseRisk reads "Risk: none" or "Risk: item N (motivo)" (several items separated with ;, N from 1
// to 6). The prefix is case-insensitive. Visual is true only when the single item is 6.
func ParseRisk(s string) (domain.RiskDecl, error) {
	bad := func() (domain.RiskDecl, error) {
		return domain.RiskDecl{}, fmt.Errorf("riesgo mal declarado %q: usá %s", s, RiskFormat)
	}
	t := strings.TrimSpace(s)
	if len(t) < 5 || !strings.EqualFold(t[:5], "risk:") {
		return bad()
	}
	rest := strings.TrimSpace(t[5:])
	if strings.EqualFold(rest, "none") {
		return domain.RiskDecl{Declared: true}, nil
	}
	d := domain.RiskDecl{Declared: true}
	for _, part := range strings.Split(rest, ";") {
		m := itemRe.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return bad()
		}
		n, err := strconv.Atoi(m[1])
		why := strings.TrimSpace(m[2])
		if err != nil || n < 1 || n > 6 || why == "" {
			return bad()
		}
		d.Items = append(d.Items, domain.RiskItem{N: n, Why: why})
	}
	d.Visual = len(d.Items) == 1 && d.Items[0].N == 6
	return d, nil
}
