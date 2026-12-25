package render

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

func TestMarkdown(t *testing.T) {
	draw := func(s string, width int, noColor bool) []row { return wrapAll(markdown(s), width, noColor) }
	read := func(rows []row) []string {
		out := make([]string, len(rows))
		for i, r := range rows {
			var b strings.Builder
			for _, c := range r {
				b.WriteString(c.Text)
			}
			out[i] = strings.TrimRight(b.String(), " ")
		}
		return out
	}
	check := func(t *testing.T, s string, width int, want ...string) {
		t.Helper()
		if got := read(draw(s, width, false)); !slices.Equal(got, want) {
			t.Errorf("%q at %d:\n%s\nwant\n%s", s, width, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	// styled are the texts drawn with a style, joined.
	styled := func(s string, want canvas.Style) string {
		var b strings.Builder
		for _, r := range draw(s, 200, false) {
			for _, c := range r {
				if c.Style == want {
					b.WriteString(c.Text)
				}
			}
		}
		return b.String()
	}

	t.Run("a table", func(t *testing.T) {
		check(t, "| Nombre | Edad | Ciudad |\n|:--|--:|:-:|\n| Ana | 5 | Bogotá |\n| **José** | 40 | Río |\n\nfin", 60,
			"Nombre   Edad   Ciudad",
			"──────────────────────",
			"Ana         5   Bogotá",
			"José       40    Río",
			"",
			"fin")
		check(t, "a|b\n---|---\n`x|y`|2 \\| 3\nsola", 60,
			"a     b",
			"───────────",
			"x|y   2 | 3",
			"sola")
		// without the row under the header there is no table
		check(t, "| a | b |", 60, "| a | b |")
		check(t, "| a | b |\n|--", 60, "| a | b |", "|--")
	})

	t.Run("a wide table", func(t *testing.T) {
		const s = "| Opción | Qué hace |\n|---|---|\n| --lang | elige el idioma en que se dicen los textos de la aplicación |\n| -h | ayuda |"
		got := read(draw(s, 30, false))
		// the second column starts at one place, three cells after the first
		const second = len("--lang") + 3
		for i, r := range got {
			if Width(r) > 30 {
				t.Errorf("too wide: %q", r)
			}
			if strings.ContainsAny(r, "│┼") {
				t.Errorf("an upright rule: %q", r)
			}
			switch cells := []rune(r); {
			case i == 1: // one thin line under the header, from end to end
				if strings.Trim(r, "─") != "" || Width(r) < second+2 {
					t.Errorf("no rule under the header: %q", r)
				}
			case len(cells) > second:
				if string(cells[second-3:second]) != "   " || cells[second] == ' ' {
					t.Errorf("not aligned: %q", r)
				}
			}
		}
		if head := styled(s, colored[tableHead]); head != "OpciónQué hace" {
			t.Errorf("header in %q", head)
		}
		all := strings.Fields(strings.Join(got, " "))
		for _, word := range strings.Fields("Opción Qué hace --lang elige el idioma en que se dicen los textos de la aplicación -h ayuda") {
			if !slices.Contains(all, word) {
				t.Errorf("%q is not whole in:\n%s", word, strings.Join(got, "\n"))
			}
		}
		// too many columns for the width: nothing is lost
		tiny := strings.Join(read(draw("|uno|dos|tres|\n|-|-|-|\n|a|b|c|", 8, false)), "")
		for _, want := range []string{"uno", "dos", "tres", "a", "b", "c"} {
			if !strings.Contains(tiny, want) {
				t.Errorf("missing %q in %q", want, tiny)
			}
		}
	})

	t.Run("a dividing line", func(t *testing.T) {
		for _, s := range []string{"---", "***", "___", "- - -"} {
			check(t, s, 10, "──────────")
		}
		check(t, "- uno\n--\n**dos**", 10, "· uno", "--", "dos")
		check(t, "```\n---\n```", 10, "", "  ---", "")
	})

	t.Run("links", func(t *testing.T) {
		link, address := colored[linkText], colored[dim]
		const s = "ver [la guía](https://x.com/a_b_c) ya"
		check(t, s, 80, "ver la guía https://x.com/a_b_c ya")
		if got := styled(s, link); got != "la guía" {
			t.Errorf("colored %q", got)
		}
		if got := styled(s, address); got != "https://x.com/a_b_c" {
			t.Errorf("gray %q", got)
		}
		check(t, "[https://x.com](https://x.com) y <https://y.com/z>", 80, "https://x.com y https://y.com/z")
		check(t, `[a](docs/uso.md "título") y [w](https://w.org/Go_(x))`, 80, "a docs/uso.md y w https://w.org/Go_(x)")

		const loose = "(ver https://es.wikipedia.org/wiki/Go_(lenguaje)). O **http://a.com/x**, ya."
		check(t, loose, 80, "(ver https://es.wikipedia.org/wiki/Go_(lenguaje)). O http://a.com/x, ya.")
		if got := styled(loose, link); got != "https://es.wikipedia.org/wiki/Go_(lenguaje)http://a.com/x" {
			t.Errorf("colored %q", got)
		}
		// what is code, or is not a link, is left as it is
		check(t, "`[a](b) https://x.com` y arr[i](x) y [a] (b) y a < b > c", 80,
			"[a](b) https://x.com y arr[i](x) y [a] (b) y a < b > c")
		if got := styled("`https://x.com`", link); got != "" {
			t.Errorf("colored inside code: %q", got)
		}
	})

	t.Run("headings", func(t *testing.T) {
		for _, noColor := range []bool{false, true} {
			seen := map[string]int{}
			for level := 1; level <= 3; level++ {
				var b strings.Builder
				for _, r := range draw(strings.Repeat("#", level)+" Título", 20, noColor) {
					fmt.Fprint(&b, r.String(), "\n")
				}
				if other, ok := seen[b.String()]; ok {
					t.Errorf("no color %v: levels %d and %d look the same", noColor, other, level)
				}
				seen[b.String()] = level
			}
		}
		check(t, "# Uno", 10, "Uno ──────")
		check(t, "## Dos", 10, "Dos")
		for _, s := range []string{"# T", "## T"} {
			if got := draw(s, 10, false)[0][0].Style.Fg; got != canvas.Gold {
				t.Errorf("%q: %v", s, got)
			}
		}
		if st := draw("### T", 10, false)[0][0].Style; st != (canvas.Style{Bold: true}) {
			t.Errorf("third: %+v", st)
		}
	})
}
