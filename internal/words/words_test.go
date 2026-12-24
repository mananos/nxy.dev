package words

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// flat reads a locale file as it is written, to see what decoding it into a map
// would hide.
func flat(data []byte) (map[string]string, []string) {
	texts, problems := map[string]string{}, []string{}
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return texts, []string{"not an object"}
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return texts, append(problems, err.Error())
		}
		key, _ := t.(string)
		var text string
		if err := d.Decode(&text); err != nil {
			return texts, append(problems, key+": "+err.Error())
		}
		if _, ok := texts[key]; ok {
			problems = append(problems, key+": repeated key")
		}
		if strings.TrimSpace(text) == "" {
			problems = append(problems, key+": empty text")
		}
		texts[key] = text
	}
	if _, err := d.Token(); err != nil {
		return texts, append(problems, err.Error())
	}
	if _, err := d.Token(); err != io.EOF {
		problems = append(problems, "something after the object")
	}
	return texts, problems
}

// data are the {names} of a text, without repeats.
func data(text string) []string {
	names := regexp.MustCompile(`\{[A-Za-z0-9_]+\}`).FindAllString(text, -1)
	sort.Strings(names)
	return slices.Compact(names)
}

// check is everything wrong with a set of locale files.
func check(files map[string][]byte) []string {
	var problems []string
	texts := map[string]map[string]string{}
	keys := map[string]bool{}
	for lang, file := range files {
		m, bad := flat(file)
		for _, p := range bad {
			problems = append(problems, lang+": "+p)
		}
		texts[lang] = m
		for k := range m {
			keys[k] = true
		}
	}
	for k := range keys {
		for lang, m := range texts {
			text, ok := m[k]
			if !ok {
				problems = append(problems, lang+": missing "+k)
				continue
			}
			for other, om := range texts {
				for _, d := range data(om[k]) {
					if !slices.Contains(data(text), d) {
						problems = append(problems, fmt.Sprintf("%s: %s lacks %s, which %s has", lang, k, d, other))
					}
				}
			}
		}
		for _, pair := range [][2]string{{".one", ".many"}, {".many", ".one"}} {
			if base, ok := strings.CutSuffix(k, pair[0]); ok && !keys[base+pair[1]] {
				problems = append(problems, k+": without "+base+pair[1])
			}
		}
	}
	sort.Strings(problems)
	return problems
}

func TestCatalogs(t *testing.T) {
	paths, err := filepath.Glob("locales/*.json")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files[strings.TrimSuffix(filepath.Base(p), ".json")] = b
	}
	for _, lang := range []string{"es", "en"} {
		if files[lang] == nil {
			t.Fatalf("no catalog for %s", lang)
		}
		if New(lang).Lang() != lang {
			t.Errorf("New(%q) is in %q", lang, New(lang).Lang())
		}
	}
	for _, p := range check(files) {
		t.Error(p)
	}

	good := `{"a": "uno {x}", "n.one": "uno", "n.many": "{n}"}`
	broken := map[string]string{
		"missing key":       `{"a": "uno {x}", "n.one": "uno"}`,
		"extra key":         `{"a": "uno {x}", "b": "dos", "n.one": "uno", "n.many": "{n}"}`,
		"missing datum":     `{"a": "uno", "n.one": "uno", "n.many": "{n}"}`,
		"other datum":       `{"a": "uno {y}", "n.one": "uno", "n.many": "{n}"}`,
		"repeated key":      `{"a": "uno {x}", "a": "uno {x}", "n.one": "uno", "n.many": "{n}"}`,
		"empty text":        `{"a": " ", "n.one": "uno", "n.many": "{n}"}`,
		"not a text":        `{"a": 1, "n.one": "uno", "n.many": "{n}"}`,
		"not an object":     `[]`,
		"something after":   good + `{}`,
		"not closed object": strings.TrimSuffix(good, "}"),
	}
	if p := check(map[string][]byte{"es": []byte(good), "en": []byte(good)}); len(p) > 0 {
		t.Errorf("good catalogs: %v", p)
	}
	for name, bad := range broken {
		if p := check(map[string][]byte{"es": []byte(good), "en": []byte(bad)}); len(p) == 0 {
			t.Errorf("%s: passes", name)
		}
	}
	alone := []byte(`{"n.one": "uno"}`)
	if p := check(map[string][]byte{"es": alone, "en": alone}); len(p) == 0 {
		t.Error("a plural with one form passes")
	}
}

// translated are phrases copied from the Spanish: what to say instead, and a text
// that has one.
var translated = []struct{ phrase, instead, bad string }{
	{"«", "English quotes", "«max is not a level."},
	{"»", "English quotes", "max» is not a level."},
	{"with keys", `"with secrets"`, "the command names a file with keys"},
	{"in this chat", `"for this chat"`, "yes, in this chat"},
	{"any more", `"no longer"`, "the model is not available any more"},
	{"go on with", `"continue" or "resume"`, "you cannot go on with it"},
	{"i could not", `"could not", without "I"`, "I could not save the chat"},
}

// tone is every text of a catalog that sounds translated.
func tone(texts map[string]string) []string {
	var problems []string
	for k, text := range texts {
		for _, r := range translated {
			if strings.Contains(strings.ToLower(text), r.phrase) {
				problems = append(problems, fmt.Sprintf("%s: %q says %q, use %s", k, text, r.phrase, r.instead))
			}
		}
	}
	sort.Strings(problems)
	return problems
}

func TestEnglishTone(t *testing.T) {
	b, err := os.ReadFile("locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	texts, bad := flat(b)
	if len(bad) > 0 || len(texts) == 0 {
		t.Fatalf("en.json: %d texts, %v", len(texts), bad)
	}
	for _, p := range tone(texts) {
		t.Error(p)
	}
	for _, r := range translated {
		if p := tone(map[string]string{"bad": r.bad}); len(p) == 0 {
			t.Errorf("%q passes", r.bad)
		}
	}
}

func TestWords(t *testing.T) {
	t.Run("Say", func(t *testing.T) {
		if got, want := New("es").Say("shell.unknown_command", "command", "foo"), "No conozco /foo. /help muestra los comandos."; got != want {
			t.Errorf("es: %q, want %q", got, want)
		}
		if got, want := New("en").Say("shell.leave_hint"), "Ctrl+C again to exit"; got != want {
			t.Errorf("en: %q, want %q", got, want)
		}
		w := &Words{texts: map[string]string{
			"two":          "{a} y {b}",
			"files.one":    "un archivo en {dir}",
			"files.many":   "{n} archivos en {dir}",
			"failed":       "falló: {cause}",
			"gone":         "no está {name}",
			"with.a.cause": "dentro: {why}",
		}}
		cases := []struct{ got, want string }{
			// what a datum says is not filled again
			{w.Say("two", "a", "{b}", "b", 2), "{b} y 2"},
			{w.Say("two", "a", 1), "1 y {b}"},
			{w.Say("files", "n", 1, "dir", "x"), "un archivo en x"},
			{w.Say("files", "n", 0, "dir", "x"), "0 archivos en x"},
			{w.Say("files", "n", 2, "dir", "x"), "2 archivos en x"},
			{w.Say("nobody"), "nobody"},
			{w.Say("with.a.cause", "why", NewFault("gone", "name", "z")), "dentro: no está z"},
		}
		for _, c := range cases {
			if c.got != c.want {
				t.Errorf("%q, want %q", c.got, c.want)
			}
		}
	})

	t.Run("Every", func(t *testing.T) {
		got := Every("shell.leave_hint")
		slices.Sort(got)
		want := []string{New("es").Say("shell.leave_hint"), New("en").Say("shell.leave_hint")}
		slices.Sort(want)
		if !slices.Equal(got, want) || got[0] == got[1] {
			t.Errorf("Every = %q, want %q", got, want)
		}
	})

	t.Run("Fault", func(t *testing.T) {
		w := &Words{texts: map[string]string{
			"gone":   "no está {name}",
			"failed": "falló: {cause}",
		}}
		gone := NewFault("gone", "name", "z")
		failed := NewFault("failed").Because(gone)
		foreign := errors.New("disk on fire")
		if !errors.Is(failed, NewFault("failed")) || !errors.Is(failed, NewFault("gone")) || errors.Is(gone, NewFault("failed")) {
			t.Error("errors.Is does not tell faults apart")
		}
		if !errors.Is(NewFault("failed").Because(foreign), foreign) {
			t.Error("the cause is lost")
		}
		var found *Fault
		if !errors.As(fmt.Errorf("x: %w", gone), &found) || found.Key != "gone" {
			t.Error("errors.As does not find it")
		}
		if s := gone.Error(); !strings.Contains(s, "gone") || !strings.Contains(s, "z") {
			t.Errorf("Error() says neither the key nor the data: %q", s)
		}
		cases := []struct {
			err  error
			want string
		}{
			{nil, ""},
			{foreign, "disk on fire"},
			{gone, "no está z"},
			{failed, "falló: no está z"},
			{NewFault("failed").Because(foreign), "falló: disk on fire"},
			{NewFault("failed").Because(fmt.Errorf("at y: %w", gone)), "falló: at y: no está z"},
			{fmt.Errorf("at y: %w", failed), "at y: falló: no está z"},
			{errors.Join(gone, foreign, gone), "no está z\ndisk on fire\nno está z"},
			{fmt.Errorf("%w and %w", foreign, gone), "disk on fire and no está z"},
			{fmt.Errorf("both: %w", errors.Join(gone, failed)), "both: no está z\nfalló: no está z"},
		}
		for _, c := range cases {
			if got := w.Error(c.err); got != c.want {
				t.Errorf("%v: %q, want %q", c.err, got, c.want)
			}
		}
	})

	t.Run("Match", func(t *testing.T) {
		for tag, want := range map[string]string{
			"es": "es", "ES": "es", "es-AR": "es", "es_AR.UTF-8": "es", "es.UTF-8": "es", "es@euro": "es",
			"en": "en", "en_US.UTF-8": "en", "fr-FR": "en", "est": "en", "C": "en", "POSIX": "en", "": "en",
		} {
			if got := Match(tag); got != want {
				t.Errorf("Match(%q) = %q, want %q", tag, got, want)
			}
		}
	})

	t.Run("Pick", func(t *testing.T) {
		cases := []struct {
			asked []string
			want  string
		}{
			{nil, "en"},
			{[]string{"", ""}, "en"},
			{[]string{"", "es-ES", "en"}, "es"},
			{[]string{"fr", "es"}, "en"},
		}
		for _, c := range cases {
			if got := Pick(c.asked...); got != c.want {
				t.Errorf("Pick(%q) = %q, want %q", c.asked, got, c.want)
			}
		}
	})
}
