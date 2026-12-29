package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
	"github.com/mananos/nxy.dev/v2/internal/ptytest"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// noKeys empties the variables of the machine that would give a provider.
func noKeys(t *testing.T) {
	t.Helper()
	for _, name := range pi.KeyVars() {
		t.Setenv(name, "")
	}
}

// contents is every file under dirs, with what it holds.
func contents(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			out[path] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// doctorWorld is a machine where all is well, in Spanish, with an account saved
// in the Pi of the person.
func doctorWorld(t *testing.T) (w *shellWorld, agent string) {
	t.Helper()
	noKeys(t)
	w = newShellWorld(t)
	optionalTools(t, "1.3.0", "16.0.0", "0.9.1")
	t.Setenv(shellTestVar, "1") // the node of the fake Pi says its version
	agent = os.Getenv("PI_CODING_AGENT_DIR")
	mustWrite(t, filepath.Join(agent, "auth.json"), `{"anthropic":{"type":"oauth","access":"token-secreto"}}`)
	mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"lang":"es"}}`)
	return w, agent
}

// says checks that a line of out, the one of the check name, has mark and detail.
func says(t *testing.T, out, mark, name, detail string) {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), mark+" "+name+" "); ok && strings.Contains(rest, detail) {
			return
		}
	}
	t.Errorf("no line %q %q with %q:\n%s", mark, name, detail, out)
}

func TestDoctor(t *testing.T) {
	t.Run("all is well and nothing changes", func(t *testing.T) {
		w, agent := doctorWorld(t)
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := shellMemory(dir).Learn(context.Background(), "una cosa", nil); err != nil {
			t.Fatal(err)
		}
		before := contents(t, w.home, agent, dir)

		code, out, errs := runCmd(t, "", "doctor")
		if code != 0 {
			t.Fatalf("exit %d, %q %q", code, out, errs)
		}
		says(t, out, "✓", "nxy", version.Version)
		says(t, out, "✓", "Node", kit.NodeVersion)
		says(t, out, "✓", "Pi", "99.0.0")
		says(t, out, "✓", "Proveedor", "anthropic, con tu cuenta")
		says(t, out, "✓", "Búsqueda en la web", "instalada")
		says(t, out, "✓", "Memoria", "guardadas: 1")
		says(t, out, "✓", "git", ".")
		says(t, out, "·", "Terminal", "sin una terminal")
		for _, want := range []string{"Todo en orden.", "No cambié nada ni mandé nada.", "nxy doctor --copy"} {
			if !strings.Contains(out, want) {
				t.Errorf("does not say %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "token-secreto") || strings.Contains(out, "Arreglo") || strings.Contains(out, "\x1b") {
			t.Errorf("%q", out)
		}
		if after := contents(t, w.home, agent, dir); !maps.Equal(before, after) {
			t.Errorf("files changed: %v, then %v", maps.Keys(before), maps.Keys(after))
		}
		if len(w.calls("pi")) != 0 {
			t.Error("Pi was opened")
		}
	})

	t.Run("each warning has its fix", func(t *testing.T) {
		_, agent := doctorWorld(t)
		root := filepath.Dir(filepath.Dir(filepath.Dir(os.Getenv("NXY_PI"))))
		mustWrite(t, filepath.Join(root, "package.json"), `{"version":"`+pi.MinVersion+`"}`)
		mustWrite(t, filepath.Join(agent, "settings.json"), `{}`)

		code, out, errs := runCmd(t, "", "doctor")
		if code != 0 {
			t.Fatalf("exit %d, %q %q", code, out, errs)
		}
		says(t, out, "!", "Pi", pi.MinVersion)
		says(t, out, "!", "Búsqueda en la web", "falta")
		for _, want := range []string{"Arreglo: npm i -g " + pi.Package + "@" + pi.TestedVersion, "Arreglo: nxy shell --check", "Anda, con 2 avisos."} {
			if !strings.Contains(out, want) {
				t.Errorf("does not say %q:\n%s", want, out)
			}
		}
	})

	t.Run("the search turned off is no warning", func(t *testing.T) {
		w, agent := doctorWorld(t)
		mustWrite(t, filepath.Join(agent, "settings.json"), `{}`)
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"lang":"es","web":false}}`)
		code, out, _ := runCmd(t, "", "doctor")
		says(t, out, "✓", "Búsqueda en la web", "apagada")
		if code != 0 {
			t.Errorf("exit %d, %q", code, out)
		}
	})

	t.Run("without what is needed it fails and installs nothing", func(t *testing.T) {
		noKeys(t)
		w := newBareWorld(t)
		t.Setenv("PI_CODING_AGENT_DIR", "")
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"lang":"es"}}`)

		code, out, errs := runCmd(t, "", "doctor")
		if code != 1 {
			t.Fatalf("exit %d, %q %q", code, out, errs)
		}
		says(t, out, "×", "Node", "falta")
		says(t, out, "×", "Pi", "falta")
		says(t, out, "×", "Proveedor", "falta")
		says(t, out, "!", "git", "falta")
		says(t, out, "✓", "Memoria", "todavía no hay nada guardado")
		if !strings.Contains(out, "No anda") || strings.Contains(out, question) {
			t.Errorf("%q", out)
		}
		if _, err := os.Stat(w.tools); err == nil || w.asked.Load() != 0 {
			t.Errorf("it installed: %d downloads", w.asked.Load())
		}
		if _, err := os.Stat(filepath.Join(w.home, "nxy.db")); err == nil {
			t.Error("it made the database")
		}
		w.untouched()
	})

	t.Run("in English", func(t *testing.T) {
		w, _ := doctorWorld(t)
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"lang":"en"}}`)
		code, out, _ := runCmd(t, "", "doctor")
		says(t, out, "✓", "Provider", "anthropic, with your account")
		if code != 0 || !strings.Contains(out, "All good.") {
			t.Errorf("exit %d, %q", code, out)
		}
	})

	t.Run("in a terminal it says its size", func(t *testing.T) {
		doctorWorld(t)
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		s, err := ptytest.Start([]string{self, "doctor"}, []string{shellTestVar + "=1"}, 120, 30)
		if errors.Is(err, ptytest.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		for _, want := range []string{"120 × 30", "nxy doctor --copy"} {
			if err := s.Expect(want, shellWait); err != nil {
				t.Fatal(err)
			}
		}
		if code, err := s.Wait(shellWait); err != nil || code != 0 {
			t.Errorf("exit %d, %v\n%s", code, err, s.Output())
		}
	})

	t.Run("an unknown option", func(t *testing.T) {
		doctorWorld(t)
		if code, out, errs := runCmd(t, "", "doctor", "--fix"); code != 1 || out != "" || !strings.Contains(errs, "nxy doctor [--copy]") {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}
	})

	t.Run("it is of the installed shell", func(t *testing.T) {
		if !update.Owns("doctor") {
			t.Error("doctor is not of the shell")
		}
	})
}

func TestDoctorSplitsBetweenWords(t *testing.T) {
	said := words.New("es")
	long := strings.Repeat("palabras enteras ", 12)
	command := "npm i -g " + pi.Package + "@" + pi.TestedVersion
	checks := []checkup{
		{health: warned, name: "shell.doctor.name.web", detail: strings.TrimSpace(long), fix: strings.TrimSpace(long), prose: true},
		{health: warned, name: "shell.doctor.name.pi", detail: "1.0.0", fix: command},
	}
	plain := func(text string, _ canvas.Style) string { return text }

	rows := doctorLines(said, checks, 80, false, plain)
	indent := canvas.Width(said.Say("shell.doctor.name.web")) + 5
	for i, row := range rows {
		if canvas.Width(row) > 80 && !strings.HasSuffix(row, command) {
			t.Errorf("too wide: %q", row)
		}
		if i > 0 && !strings.Contains(row, said.Say("shell.doctor.name.pi")) && !strings.HasPrefix(row, strings.Repeat(" ", indent)) {
			t.Errorf("another indent: %q", row)
		}
	}
	for _, word := range strings.Fields(strings.Join(rows[:len(rows)-2], " ")) {
		if strings.HasPrefix(word, "palab") && word != "palabras" || strings.HasPrefix(word, "enter") && word != "enteras" {
			t.Errorf("a word is cut: %q", word)
		}
	}
	if !strings.HasSuffix(rows[len(rows)-1], command) {
		t.Errorf("the command is split: %q", rows[len(rows)-1])
	}
	if whole := doctorLines(said, checks, 0, false, plain); len(whole) != 4 {
		t.Errorf("without a terminal it splits: %q", whole)
	}

	help := said.Say("shell.doctor.help")
	split := doctorSplit(help, 2, 80)
	if len(split) != 2 || strings.Join(split, " ") != help {
		t.Errorf("%q", split)
	}
}

// TestDoctorCloudCredentials: the credentials of Vertex and of Bedrock that Pi
// takes without a key count, those that are not whole do not, and no value of
// them is shown nor copied.
func TestDoctorCloudCredentials(t *testing.T) {
	var copied string
	old := copyOut
	copyOut = func(text string, _ io.StringWriter) error { copied = text; return nil }
	t.Cleanup(func() { copyOut = old })

	const value = "valor-secreto"
	// doctor runs with env alone, and with the default credentials of Google in
	// the home if adc.
	doctor := func(t *testing.T, env map[string]string, adc bool) (code int, out string) {
		t.Helper()
		_, agent := doctorWorld(t)
		mustWrite(t, filepath.Join(agent, "auth.json"), `{}`)
		home := filepath.Join(t.TempDir(), value)
		if adc {
			mustWrite(t, filepath.Join(home, ".config", "gcloud", "application_default_credentials.json"), `{}`)
		}
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		for _, name := range []string{"GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "GOOGLE_CLOUD_LOCATION", "GOOGLE_APPLICATION_CREDENTIALS", "AWS_SECRET_ACCESS_KEY"} {
			t.Setenv(name, "")
		}
		for name, v := range env {
			t.Setenv(name, v)
		}
		copied = ""
		code, out, errs := runCmd(t, "", "doctor", "--copy")
		for _, text := range []string{out, errs, copied} {
			if strings.Contains(text, value) {
				t.Errorf("a value is seen:\n%s", text)
			}
		}
		return code, out
	}
	key := filepath.Join(t.TempDir(), value+".json")
	mustWrite(t, key, `{}`)
	place := map[string]string{"GOOGLE_CLOUD_PROJECT": value, "GOOGLE_CLOUD_LOCATION": value}

	for _, c := range []struct {
		name, provider string
		env            map[string]string
		adc            bool
	}{
		{"the default credentials", "google-vertex", place, true},
		{"a file named, and the other name of the project", "google-vertex",
			map[string]string{"GOOGLE_APPLICATION_CREDENTIALS": key, "GCLOUD_PROJECT": value, "GOOGLE_CLOUD_LOCATION": value}, false},
		{"a profile", "amazon-bedrock", map[string]string{"AWS_PROFILE": value}, false},
		{"an access key with its secret", "amazon-bedrock", map[string]string{"AWS_ACCESS_KEY_ID": value, "AWS_SECRET_ACCESS_KEY": value}, false},
		{"a bearer token", "amazon-bedrock", map[string]string{"AWS_BEARER_TOKEN_BEDROCK": value}, false},
		{"a role of a container", "amazon-bedrock", map[string]string{"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI": value}, false},
		{"the whole address of the role", "amazon-bedrock", map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": value}, false},
		{"a web identity", "amazon-bedrock", map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": value}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out := doctor(t, c.env, c.adc)
			if code != 0 {
				t.Errorf("exit %d", code)
			}
			says(t, out, "✓", "Proveedor", c.provider)
			says(t, copied, "✓", "Proveedor", c.provider)
		})
	}

	for _, c := range []struct {
		name string
		env  map[string]string
		adc  bool
	}{
		{"no project", map[string]string{"GOOGLE_CLOUD_LOCATION": value}, true},
		{"no location", map[string]string{"GOOGLE_CLOUD_PROJECT": value}, true},
		{"no credentials", place, false},
		{"a file named that is not there", map[string]string{"GOOGLE_APPLICATION_CREDENTIALS": value,
			"GOOGLE_CLOUD_PROJECT": value, "GOOGLE_CLOUD_LOCATION": value}, true},
		{"an access key without its secret", map[string]string{"AWS_ACCESS_KEY_ID": value}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out := doctor(t, c.env, c.adc)
			if code != 1 {
				t.Errorf("exit %d", code)
			}
			says(t, out, "×", "Proveedor", "falta")
		})
	}
}

func TestDoctorCopy(t *testing.T) {
	var copied string
	var failing error
	old := copyOut
	copyOut = func(text string, _ io.StringWriter) error { copied = text; return failing }
	t.Cleanup(func() { copyOut = old })

	w, agent := doctorWorld(t)
	project := filepath.Join(t.TempDir(), "cliente-secreto")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("OPENAI_API_KEY", "sk-del-entorno")
	mustWrite(t, filepath.Join(agent, "auth.json"), `{"empresa-de-juan":{"type":"api_key","key":"clave-guardada"}}`)
	mustWrite(t, filepath.Join(agent, "models.json"), `{"providers":{"servidor-de-juan":{"apiKey":"clave-del-servidor"}}}`)

	code, out, errs := runCmd(t, "", "doctor", "--copy")
	if code != 0 || !strings.Contains(out, "Copié el resumen") {
		t.Fatalf("exit %d, %q %q", code, out, errs)
	}
	says(t, copied, "✓", "Pi", "99.0.0")
	says(t, copied, "✓", "Proveedor", "openai, con una clave del entorno")
	says(t, copied, "✓", "Proveedor", "otro, con tu clave")
	private := []string{w.home, agent, project, filepath.ToSlash(w.home), os.Getenv("NXY_PI"), os.TempDir(),
		"cliente-secreto", "juan", "clave-", "sk-del-entorno", "\x1b"}
	for _, name := range []string{os.Getenv("USERNAME"), os.Getenv("USER")} {
		if len(name) > 3 {
			private = append(private, name)
		}
	}
	for _, p := range private {
		if strings.Contains(strings.ToLower(copied), strings.ToLower(p)) {
			t.Errorf("copied %q:\n%s", p, copied)
		}
	}

	failing = errors.New("sin portapapeles")
	code, out, errs = runCmd(t, "", "doctor", "--copy")
	if code != 1 || !strings.Contains(errs, "sin portapapeles") || strings.Contains(out, "Copié el resumen") {
		t.Errorf("exit %d, %q %q", code, out, errs)
	}
}
