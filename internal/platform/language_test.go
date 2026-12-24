package platform

import (
	"runtime"
	"testing"
)

func TestSystemLanguage(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(name string) string { return vars[name] }
	}

	t.Run("the variables", func(t *testing.T) {
		cases := []struct {
			vars map[string]string
			want string
		}{
			{nil, ""},
			{map[string]string{"LANG": "es_AR.UTF-8"}, "es_AR.UTF-8"},
			{map[string]string{"LC_MESSAGES": "es_ES", "LANG": "en_US"}, "es_ES"},
			{map[string]string{"LC_ALL": "en_GB", "LC_MESSAGES": "es_ES", "LANG": "es_AR"}, "en_GB"},
			{map[string]string{"LC_ALL": "", "LANG": "es_AR"}, "es_AR"},
			{map[string]string{"LANG": "C"}, ""},
			{map[string]string{"LANG": "POSIX"}, ""},
			{map[string]string{"LANG": "C.UTF-8"}, ""},
			// the first one that is set decides, also when it says nothing
			{map[string]string{"LC_ALL": "C", "LANG": "es_AR"}, ""},
		}
		for _, c := range cases {
			if got := posixLanguage(env(c.vars)); got != c.want {
				t.Errorf("%v: %q, want %q", c.vars, got, c.want)
			}
		}
	})

	t.Run("what macOS prints", func(t *testing.T) {
		cases := []struct{ out, want string }{
			{"(\n    \"es-AR\"\n)\n", "es-AR"},
			{"(\n    \"en-US\",\n    \"es-AR\"\n)\n", "en-US"},
			{"(\n    es,\n    en\n)\n", "es"},
			{"", ""},
			{"()\n", ""},
			{"(\n)\n", ""},
			{"(\n    \"es-AR\"", ""},
			{"The domain/default pair of (kCFPreferencesAnyApplication, AppleLanguages) does not exist\n", ""},
		}
		for _, c := range cases {
			if got := appleLanguage(c.out); got != c.want {
				t.Errorf("%q: %q, want %q", c.out, got, c.want)
			}
		}
	})

	t.Run("macOS asks only when the variables say nothing", func(t *testing.T) {
		apple := func() string { return "(\n    \"es-AR\"\n)\n" }
		if got := macLanguage(env(map[string]string{"LANG": "en_US"}), apple); got != "en_US" {
			t.Errorf("with LANG: %q", got)
		}
		for _, vars := range []map[string]string{nil, {"LANG": "C"}, {"LC_ALL": "C.UTF-8"}} {
			if got := macLanguage(env(vars), apple); got != "es-AR" {
				t.Errorf("%v: %q", vars, got)
			}
		}
	})

	// each runner of the CI reads its own system
	t.Run("this system", func(t *testing.T) {
		got := SystemLanguage(env(map[string]string{"LANG": "zz_ZZ.UTF-8"}))
		if runtime.GOOS == "windows" {
			if got == "" || got == "zz_ZZ.UTF-8" {
				t.Errorf("the language of the interface: %q", got)
			}
			return
		}
		if got != "zz_ZZ.UTF-8" {
			t.Errorf("LANG: %q", got)
		}
	})
}
