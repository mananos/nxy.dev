package filter

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestScripts(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, file := range []string{
		"x.sh", "x.py", "x.js", "x.ts", "x.rb", "x.ps1", "x.bat", "x.go", "y.go", "tool",
		"package.json", "Makefile", "justfile", "other.mk", "sub/x.sh", "sub/package.json", "sub/Makefile", "src/deep/keep",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stat := func(path string) (bool, bool) {
		info, err := os.Stat(path)
		return err == nil, err == nil && info.IsDir()
	}
	in := func(file string) Script { return Script{Path: filepath.Join(dir, filepath.FromSlash(file))} }
	named := func(file, name string) Script {
		s := in(file)
		s.Name = name
		return s
	}
	// the file systems of Windows do not tell a makefile from a Makefile
	same := func(a, b Script) bool {
		return a.Name == b.Name && (a.Path == b.Path || runtime.GOOS == "windows" && strings.EqualFold(a.Path, b.Path))
	}

	check := func(want []Script, commands ...string) {
		t.Helper()
		for _, command := range commands {
			got := Risks(command, dir, stat)
			if !slices.EqualFunc(got.Scripts, want, same) || got.Unseen {
				t.Errorf("Risks(%q): scripts = %v, unseen = %v, want %v", command, got.Scripts, got.Unseen, want)
			}
		}
	}
	one := func(s Script, commands ...string) {
		t.Helper()
		check([]Script{s}, commands...)
	}

	// each form
	one(in("x.sh"),
		"./x.sh", "./x.sh --force a b", "bash x.sh", "sh -e x.sh", "bash -o pipefail x.sh", "zsh ./x.sh", "source x.sh",
		". ./x.sh", "bash < x.sh", "bash -s -- a < x.sh", "chmod +x x.sh && ./x.sh", "/usr/bin/env bash x.sh",
	)
	one(in("tool"), "./tool", "./tool run")
	one(in("x.py"), "python x.py", "python3 -u x.py a", "py -3 x.py", "python -W ignore x.py", "python < x.py", ".venv/bin/python x.py")
	one(in("x.js"), "node x.js", "node --env-file .env x.js", "deno run x.js", "bun x.js", "bun run x.js")
	one(in("x.ts"), "deno run --allow-all x.ts", "deno x.ts", "tsx x.ts", "tsx watch x.ts", "bun run ./x.ts")
	check([]Script{in("x.js"), in("x.ts")}, "node -r ./x.js x.ts", "node --import=./x.js x.ts")
	one(in("x.rb"), "ruby x.rb", "ruby -I lib x.rb")
	one(in("x.ps1"),
		"powershell -File x.ps1", "pwsh -NoProfile -ExecutionPolicy Bypass -File ./x.ps1 -Name a", "powershell -f x.ps1",
		`powershell -Command "& ./x.ps1"`, "pwsh x.ps1",
	)
	one(in("x.bat"), "cmd /c x.bat", "cmd //c x.bat", `cmd /c "call x.bat"`, "cmd /c x")
	one(in("x.go"), "go run x.go", "go run -tags a x.go --flag")
	check([]Script{in("x.go"), in("y.go")}, "go run x.go y.go")
	one(named("package.json", "build"),
		"npm run build", "npm run-script build -- --x", "pnpm run build", "pnpm build", "yarn run build", "yarn build",
		"bun run build", "npm --silent run build", "node --run build",
	)
	one(named("package.json", "test"), "npm test", "npm t", "pnpm test", "yarn test", "bun test", "npm run test")
	one(named("package.json", "start"), "npm start", "pnpm start", "yarn start", "bun start")
	one(named("sub/package.json", "build"), "npm --prefix sub run build", "pnpm -C sub build", "yarn --cwd sub build", "cd sub && npm run build")
	one(named("package.json", "build"), "cd src/deep && npm run build")
	one(named("Makefile", ""), "make", "make -j 4", "make -k")
	one(named("Makefile", "build"), "make build", "make -j4 build V=1", "gmake build")
	check([]Script{named("Makefile", "clean"), named("Makefile", "all")}, "make clean all")
	one(named("sub/Makefile", "build"), "make -C sub build", "cd sub; make build", "make --directory=sub build")
	one(named("other.mk", "build"), "make -f other.mk build", "make --file=other.mk build")
	one(named("justfile", ""), "just")
	one(named("justfile", "deploy"), "just deploy", "just deploy prod", "cd src/deep && just deploy")

	// behind what runs others
	one(in("x.sh"),
		"sudo ./x.sh", "env A=1 ./x.sh", "timeout 5 bash x.sh", "nohup ./x.sh &", "bash -c './x.sh'", `sh -lc "bash x.sh"`,
		"ls | xargs ./x.sh", `find . -exec ./x.sh {} \;`, "echo $(./x.sh)", "(./x.sh)", "watch ./x.sh", "eval ./x.sh",
		"wsl ./x.sh",
	)
	one(in("x.ts"), "npx tsx x.ts", "npx -y tsx x.ts", "pnpm exec tsx x.ts", "yarn dlx tsx x.ts", "bunx tsx x.ts", "npm exec tsx x.ts")
	one(in("x.py"), "uv run x.py", "uv run python x.py", "poetry run python x.py")

	// after a cd
	one(in("sub/x.sh"), "cd sub && ./x.sh", "cd sub; bash x.sh", "pushd sub && source x.sh")
	one(in("x.sh"), "(cd sub) && ./x.sh")

	// several possible paths
	check([]Script{in("x.sh"), in("later/x.sh")}, "cd later; ./x.sh")

	// the home folder
	one(Script{Path: filepath.Join(home, "h.sh")}, "~/h.sh", `bash "$HOME/h.sh"`)

	// it cannot be told which
	for _, command := range []string{
		`bash "$f"`, "./$name.sh", `python "scripts/$x.py"`, "bash *.sh", `source "$(which x)"`, `cd "$D" && ./x.sh`,
		`cd "$D" && npm run build`, `cd "$D" && make`, "npm run \"$s\"", `make "$t"`, "xargs bash", `find . -exec sh {} \;`,
		"cat x.sh | bash", "source <(cat x.sh)", "npm run build -w pkg", "pnpm --filter app build", "pnpm -r test",
		"yarn workspace app build", `powershell -File "$f"`, "deno run https://x/y.ts", "deno task build",
		"make -C nowhere build",
	} {
		if got := Risks(command, dir, stat); !got.Unseen {
			t.Errorf("Risks(%q): unseen = false, scripts = %v", command, got.Scripts)
		}
	}

	// run none
	check(nil,
		"ls", "cat x.sh", "vim x.py", "chmod +x x.sh", "git add x.sh", "bash -c 'ls'", "bash <<EOF\nls\nEOF", "echo ls | sh",
		"bash --version", "python -c 'print(1)'", "python -m pytest", "python --version", "node -e 'x()'", "node -v",
		"node --test", "ruby -e 'puts 1'", "go run .", "go run ./cmd/x", "go test ./...", "go build x.go", "npm install",
		"npm run", "yarn", "yarn add x", "pnpm install", "bun build x.ts", "make -n build", "make --version", "just --list",
		"powershell -Command ls", "cmd /c dir", "/usr/bin/grep a x.sh", "/bin/ls", "x.sh",
		// in another machine or a container, whose files are not these
		"ssh host ./x.sh", "ssh host 'bash x.sh'", "docker exec c bash x.sh", "kubectl exec p -- bash x.sh",
	)

	// paths as Windows and Git Bash write them
	if runtime.GOOS != "windows" {
		return
	}
	slashed := filepath.ToSlash(dir)
	msys := "/" + strings.ToLower(slashed[:1]) + slashed[2:]
	one(in("x.sh"), `'`+msys+`/x.sh'`, `bash '`+msys+`/x.sh'`, `bash "`+slashed+`/x.sh"`, `bash '`+dir+`\x.sh'`, `'.\x.sh'`)
	one(in("x.ps1"),
		`powershell -File '.\x.ps1'`, `powershell -Command ".\x.ps1"`, `powershell -c "& '`+dir+`\x.ps1'"`,
		`cmd /c "powershell -File .\x.ps1"`,
	)
	one(in("x.bat"), `cmd /c ".\x.bat"`, `cmd //c '`+dir+`\x.bat'`)
}
