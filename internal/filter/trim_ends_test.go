package filter

import (
	"fmt"
	"strings"
	"testing"
)

// TestTrimTo: with more than fits, the first errors and the last ones stay, and
// what is missing is counted.
func TestTrimTo(t *testing.T) {
	const most = 20_000
	gap := func(n int) string { return fmt.Sprintf("… faltan %d", n) }
	var many []string
	for i := range 1500 {
		many = append(many, fmt.Sprintf("src/a%d.ts(3,5): error TS2322: Type 'A%d' is not assignable.", i, i))
	}
	noErrors := numbered("paso %d de la construcción", 1, 3000)

	for name, one := range map[string]struct {
		lines []string
		cut   bool
	}{
		"only errors":                    {many, true},
		"errors among what went well":    {append(append(noErrors[:len(noErrors):len(noErrors)], many...), noErrors...), true},
		"a failure without a known sign": {noErrors, true},
		"what fits":                      {many[:100], false},
	} {
		t.Run(name, func(t *testing.T) {
			output := strings.Join(one.lines, "\n")
			got := TrimTo("npx tsc", output, true, most, gap)
			if !one.cut {
				if got.Text != output {
					t.Errorf("%d of %d bytes", len(got.Text), len(output))
				}
				return
			}
			first, last := one.lines[0], one.lines[len(one.lines)-1]
			if name == "errors among what went well" {
				first = many[0]
			}
			if len(got.Text) > most+most/20 || !strings.Contains(got.Text, first+"\n") || !strings.HasSuffix(got.Text, last) {
				t.Fatalf("%d bytes, starts with %q", len(got.Text), got.Text[:80])
			}
			missing, kept := 0, 0
			for _, line := range strings.Split(got.Text, "\n") {
				var n int
				if _, err := fmt.Sscanf(line, "… faltan %d", &n); err == nil {
					missing += n
				} else {
					kept++
				}
			}
			if got.Total != len(one.lines) || got.Read != kept || missing+kept != got.Total {
				t.Errorf("total %d, read %d; the text has %d and says that %d are missing", got.Total, got.Read, kept, missing)
			}
		})
	}

	t.Run("what was asked to be read is whole", func(t *testing.T) {
		output := strings.Join(many, "\n")
		if got := TrimTo("cat errores.log", output, false, most, gap); got.Text != output {
			t.Errorf("%d of %d bytes", len(got.Text), len(output))
		}
	})
}
