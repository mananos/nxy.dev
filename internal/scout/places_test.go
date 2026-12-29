package scout

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/repomap"
)

func placesAt(f Found) []string {
	var out []string
	for _, p := range f.Places {
		out = append(out, fmt.Sprintf("%s:%d", p.Path, p.Line))
	}
	return out
}

// placesEngines answers the index by term over names and paths, and rg by pattern.
func placesEngines(defs []repomap.Row, rg map[string][]RgRow) Engines {
	return Engines{
		Build: func(bool) (IndexInfo, error) { return IndexInfo{}, nil },
		Query: func(term string, _ int) []repomap.Row {
			var out []repomap.Row
			for _, r := range defs {
				if strings.Contains(strings.ToLower(r.Name+" "+r.Path), strings.ToLower(term)) {
					out = append(out, r)
				}
			}
			return out
		},
		RgFound: func() bool { return true },
		Rg: func(pattern string, o RgOpts) RgResult {
			key := pattern
			if o.Word {
				key = "-w:" + pattern
			}
			return RgResult{OK: true, Rows: rg[key]}
		},
		Relations: func(string, string) CodeResult { return CodeResult{Reason: "not-installed"} },
	}
}

func TestPlaces(t *testing.T) {
	defs := []repomap.Row{
		{Path: "a/one.go", Line: 4, Kind: "func", Name: "Cancel", Sig: "func Cancel()"},
		{Path: "a/booking_test.go", Line: 2, Kind: "func", Name: "TestCancelBooking", Sig: "func TestCancelBooking(t)"},
		{Path: "b/two.go", Line: 8, Kind: "func", Name: "CancelBooking", Sig: "func CancelBooking()"},
	}
	rg := map[string][]RgRow{
		"cancel": {
			{Path: "README.md", Line: 1, Text: "cancel a booking"},
			{Path: "b/two.go", Line: 8, Text: "func CancelBooking() {"},
			{Path: "c/three.go", Line: 5, Text: "// cancel the booking"},
		},
		"booking": {{Path: "c/three.go", Line: 5, Text: "// cancel the booking"}},
	}

	t.Run("question", func(t *testing.T) {
		built := 0
		e := placesEngines(defs, rg)
		e.Build = func(force bool) (IndexInfo, error) { built++; return IndexInfo{}, nil }
		f := Places("where do we cancel a booking", SearchOpts{}, e)
		want := []string{"b/two.go:8", "a/one.go:4", "c/three.go:5", "a/booking_test.go:2", "README.md:1"}
		if got := placesAt(f); !slices.Equal(got, want) {
			t.Errorf("places = %v, want %v", got, want)
		}
		if built != 1 {
			t.Errorf("the index is brought up to date in every search: %d builds", built)
		}
		if p := f.Places[0]; p.Name != "CancelBooking" || p.Kind != "func" || p.Text != "func CancelBooking()" {
			t.Errorf("what there is = %+v", p)
		}
	})

	t.Run("few and hidden", func(t *testing.T) {
		var many []repomap.Row
		for i := range 40 {
			many = append(many, repomap.Row{Path: fmt.Sprintf("m/f%02d.go", i), Line: 1, Kind: "func", Name: "Cancel"})
		}
		for i := range 9 {
			many = append(many, repomap.Row{Path: "aaa.go", Line: i + 1, Kind: "func", Name: "Cancel"})
		}
		e := placesEngines(many, nil)
		e.Hidden = func(path string) bool { return path == "m/f00.go" }
		f := Places("cancel the thing", SearchOpts{}, e)
		got := placesAt(f)
		if len(got) != maxPlaces || slices.Contains(got, "m/f00.go:1") {
			t.Errorf("places = %v", got)
		}
		if slices.Contains(got, "aaa.go:4") {
			t.Errorf("one file takes all the places: %v", got)
		}
	})

	users := map[string][]RgRow{"-w:CancelBooking": {
		{Path: "a/booking_test.go", Line: 3, Text: "CancelBooking()"},
		{Path: "b/two.go", Line: 8, Text: "func CancelBooking() {"},
		{Path: "d/use.go", Line: 7, Text: "CancelBooking()"},
	}}

	t.Run("symbol without codegraph", func(t *testing.T) {
		f := Places("CancelBooking", SearchOpts{Codegraph: true}, placesEngines(defs, users))
		want := []string{"b/two.go:8", "d/use.go:7", "a/booking_test.go:2", "a/booking_test.go:3"}
		if got := placesAt(f); !slices.Equal(got, want) {
			t.Errorf("places = %v, want %v", got, want)
		}
		if f.Codegraph != "not-installed" || !slices.Contains(f.Degraded, "codegraph:not-installed") {
			t.Errorf("codegraph = %q degraded = %v", f.Codegraph, f.Degraded)
		}
	})

	t.Run("symbol with codegraph", func(t *testing.T) {
		e := placesEngines(defs, users)
		var asked string
		e.Relations = func(kind, symbol string) CodeResult {
			asked = kind + " " + symbol
			return CodeResult{OK: true, Text: "Callers of \"CancelBooking\" (1):\n\n" +
				"function CancelBooking (go) — b/two.go:8\nfunction    Handle\n  e/handler.go:21\n"}
		}
		f := Places("CancelBooking()", SearchOpts{Codegraph: true}, e)
		want := []string{"b/two.go:8", "e/handler.go:21", "a/booking_test.go:2"}
		if got := placesAt(f); !slices.Equal(got, want) {
			t.Fatalf("places = %v, want %v", got, want)
		}
		if asked != "callers CancelBooking" || f.Codegraph != "ok" {
			t.Errorf("asked %q codegraph %q", asked, f.Codegraph)
		}
		if p := f.Places[1]; p.Name != "Handle" || p.Source != "codegraph" {
			t.Errorf("caller = %+v", p)
		}
	})

	t.Run("nothing to search", func(t *testing.T) {
		f := Places("where is it", SearchOpts{}, placesEngines(defs, rg))
		if len(f.Places) != 0 || f.Places == nil || !slices.Contains(f.Degraded, "no-terms") {
			t.Errorf("found = %+v", f)
		}
	})
}
