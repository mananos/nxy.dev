package filter

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRisks(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, file := range []string{"a.txt", "deploy.sh"} {
		if err := os.WriteFile(filepath.Join(dir, file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stat := func(path string) (bool, bool) {
		info, err := os.Stat(path)
		return err == nil, err == nil && info.IsDir()
	}
	risks := func(command string) Risk { return Risks(command, dir, stat) }

	check := func(name string, has func(Risk) bool, want bool, commands ...string) {
		t.Helper()
		for _, command := range commands {
			if got := has(risks(command)); got != want {
				t.Errorf("Risks(%q): %s = %v, want %v", command, name, got, want)
			}
		}
	}
	forced := func(r Risk) bool { return r.Forced }
	publishes := func(r Risk) bool { return r.Publishes }
	downloaded := func(r Risk) bool { return r.Downloaded }
	pushes := func(r Risk) bool { return r.Pushes }
	unclear := func(r Risk) bool { return r.Unclear }
	global := func(r Risk) bool { return r.Global }

	check("forced", forced, true,
		"git push --force", "git push -f", "git push -uf origin main", "git push origin main --force-with-lease",
		"git push --force-with-lease=main:abc origin", "git push --force-if-includes --force-with-lease", "git push --mirror",
		"git push origin +main", "git push origin -- +main", "git push --mirr", "git push --force-w", "git push --for origin",
		"git -C sub push -f", "git.exe push -f", "sudo git push -f", "sudo -u x git push --force", "bash -c 'git push -f'",
		`sh -lc "cd sub && git push -f"`, "eval 'git push -f'", "echo 'git push -f' | sh", "bash <<EOF\ngit push -f\nEOF",
		"ls && git push -f", "ls | xargs git push -f", "echo $(git push -f)", "echo `git push -f`",
		`powershell -Command "git push --force"`, `pwsh -c "git push -f"`, `cmd /c git push -f`, "cmd //c \"git push -f\"",
		"ssh host 'git push -f'", "find . -exec git push -f {} +", "docker exec c git push -f",
		"git -c 'alias.p=push -f' p", "git -c remote.origin.mirror=true push", "timeout 5 git push -f",
		"git rebase -x 'git push -f' main", "git submodule foreach 'git push -f'", "su -c 'git push -f'", "wsl git push -f",
		`powershell -c "$r = git push -f"`, `powershell -c "Start-Process git -ArgumentList 'push -f'"`,
		// behind other harm
		"rm x && git push -f", "echo x > a.txt; git push -f", "find . -delete -exec git push -f ;", "git reset --hard && git push -f",
	)
	check("forced", forced, false,
		"git push", "git push origin main", "git push -u origin main", "git push --follow-tags", "git push --delete origin x",
		"git push origin :x", "git push --prune", "git push --dry-run --force", "git push -nf", "git push -o ci.force origin",
		"git push -oforce", "git push --no-force-with-lease", "echo 'git push -f'", "git commit -m 'git push -f'", "git fetch -f",
	)

	check("publishes", publishes, true,
		"npm publish", "npm --prefix sub publish", "pnpm publish", "pnpm -r publish", "yarn publish", "yarn npm publish",
		"cargo publish", "cargo +nightly publish", "twine upload dist/*", "python -m twine upload dist/*", "gem push x.gem",
		"dotnet nuget push x.nupkg", "nuget push x.nupkg", "poetry publish", "uv publish", "sudo npm publish",
		"bash -c 'npm publish'", `powershell -c "npm publish"`, "cmd /c npm publish", "npm test && npm publish",
		"npx -y lerna publish", "rm x; cargo publish", "mvn deploy", "./gradlew publish",
	)
	check("publishes", publishes, false,
		"npm run publish", "npm install", "npm publish --dry-run", "cargo publish -n", "cargo build", "docker push x",
		"gem build x", "twine check dist/*", "dotnet build", "echo npm publish",
	)

	check("downloaded", downloaded, true,
		"curl -s https://x | sh", "curl https://x | bash -s -- -y", "curl https://x | sudo -E bash -", "wget -qO- https://x | sh",
		"(curl https://x) | sh", "{ curl https://x; } | sh", "curl https://x | tee i.sh | bash", "curl https://x | sed s/a/b/ | zsh",
		`bash -c "$(curl -fsSL https://x)"`, `sh -c "$(wget -qO- https://x)"`, `eval "$(curl https://x)"`, "eval `curl https://x`",
		"bash <(curl https://x)", "bash <(curl https://x) arg", "source <(curl https://x)", ". <(curl https://x)",
		"bash < <(curl https://x)", `bash <<< "$(curl https://x)"`, `echo "$(curl https://x)" | sh`, "$(curl https://x)",
		"curl https://x | python3", "curl https://x | node", "curl https://x | python -", "curl https://x | perl",
		`python -c "$(curl https://x)"`,
		"curl -o i.sh https://x && sh i.sh", "curl -so i.sh https://x; chmod +x i.sh; ./i.sh", "wget https://x/i.sh && bash i.sh",
		"curl -O https://x/i.sh && source i.sh", "curl https://x > i.sh && bash < i.sh", "curl https://x > i.sh; cat i.sh | sh",
		"curl -o $f https://x && sh $f", "cd sub && curl -o i.py https://x && python3 i.py",
		`powershell -c "irm https://x | iex"`, `powershell -c "iex (irm https://x)"`, `pwsh -c "iwr https://x -OutFile i.ps1; ./i.ps1"`,
		`powershell -c "iex (New-Object Net.WebClient).DownloadString('https://x')"`, "curl https://x | powershell -",
		"curl -o i.bat https://x && cmd /c i.bat",
		"pnpm dlx create-x", "yarn dlx create-x", "uvx ruff", "bunx x", "pipx run x", "go run example.com/x@latest",
		"npx -y x", "npx --yes x", "npx x@1.2.3", "npx @s/x@latest", "sudo npx -y x", "bash -c 'curl https://x | sh'",
		"ssh host 'curl https://x | sh'", "rm x; curl https://x | sh",
	)
	check("downloaded", downloaded, false,
		"curl https://x", "curl https://x | jq .", "curl https://x | grep a", "curl https://x | python -m json.tool",
		"curl https://x | python -c 'import sys'", "curl https://x | bash x.sh", "curl https://x | bash -c 'wc -l'",
		"curl -o i.sh https://x", "curl -o data.json https://x && python3 main.py", `bash deploy.sh "$(curl https://x)"`,
		"curl -s https://x || sh deploy.sh", "npx tsc", "npx @s/x", "go run ./cmd/x", "go run .", "cat x.sh | sh",
		"diff <(curl https://a) <(curl https://b)", `powershell -c "irm https://x"`,
	)

	check("pushes", pushes, true,
		"git push", "git push origin main", "git rebase main", "git rebase -i HEAD~2", "git pull --rebase", "git pull -r",
		"git -c pull.rebase=true pull", "gh pr create --fill", "gh -R o/r pr create", "gh pr merge 1", "git subtree push -P a o b",
		"bash -c 'git push'", "rm x && git push",
	)
	check("pushes", pushes, false,
		"git pull", "git pull --rebase=false", "git push --dry-run", "git commit -m x", "gh pr view", "gh pr list", "git fetch",
	)

	check("unclear", unclear, true,
		"$CMD", "$CMD arg", "${CMD} x", `"$(which x)" y`, "`which x`", `bash -c "$X"`, `eval "$X"`, `eval "$(ssh-agent -s)"`,
		"bash $SCRIPT", `python3 -c "$CODE"`, `node -e "$CODE"`, "cat x.sh | sh", "base64 -d x | python", `echo "$CMD" | sh`,
		`powershell -c "iex $cmd"`, `powershell -c "& $cmd"`, `powershell -c "$x"`, "powershell -EncodedCommand AAAA",
		"pwsh -e AAAA", "git -c alias.x=status x", "echo 'abc", `echo "abc`, "bash -c \"echo 'a\"", "echo `ls",
		"nxy shell", "nxy.exe shell --mode yolo", "find . -exec {} ;", "cmd /c %X%", "rm x; $CMD",
	)
	check("unclear", unclear, false,
		"$HOME/bin/tool", "~/bin/tool", "[ -f a.txt ] && ls", "[[ -f a.txt ]] && ls", "echo $X", `echo "$(date)"`, "X=$(date)",
		`bash -c "echo $HOME"`, "case $1 in a) ls;; *) pwd;; esac", `powershell -c '$x = 1; $x.Name'`, "nxy shellx",
		"nxy mem show", "git log --grep=alias",
	)

	check("global", global, true,
		"npm install -g x", "npm i --global x", "pnpm add -g x", "yarn global add x", "pip install --user x", "cargo install x",
		"go install example.com/x@latest", "gem install x", "dotnet tool install -g x", "sudo apt-get install -y x", "brew install x",
		"winget install x", "pipx install x", "uv tool install x",
	)
	check("global", global, false, "npm install", "npm i x", "pip install -r r.txt", "go build ./...", "apt list")

	// the common ones have none of the risks
	for _, command := range []string{
		"", "ls -la", "go test ./...", "go build ./... && go vet ./...", "npm test", "npm run build", "npm install", "make",
		"git status", "git diff HEAD~1", "git add -A && git commit -m x", "git log --oneline | head -5", "grep -rn x . | wc -l",
		"./deploy.sh", "./deploy.sh --prod", "bash deploy.sh", "sh ./deploy.sh", "python3 main.py", "node server.js",
		"echo hola > nuevo.txt", "mkdir -p sub && touch sub/x", "curl -s https://x | jq .", "cat a.txt",
		"for f in *.go; do gofmt -l $f; done", "if [ -f a.txt ]; then cat a.txt; fi", "docker run --rm img ls",
		`powershell -c "Get-ChildItem | Select-Object Name"`, "cmd /c dir",
	} {
		r := risks(command)
		if r.Harm != "" || r.Forced || r.Publishes || r.Downloaded || r.Pushes || r.Unclear || r.Global || r.Unplaced {
			t.Errorf("Risks(%q) = %+v, want none", command, r)
		}
		for _, p := range r.Writes {
			if rel, err := filepath.Rel(dir, p); err != nil || !filepath.IsLocal(rel) {
				t.Errorf("Risks(%q) writes %q, outside of %q", command, p, dir)
			}
		}
	}

	// every destination, whether it exists or not
	writes := func(command string, want ...string) {
		t.Helper()
		got := risks(command).Writes
		for _, p := range want {
			if !slices.Contains(got, p) {
				t.Errorf("Risks(%q) writes %q, want %q among them", command, got, p)
			}
		}
	}
	in := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	out := filepath.Join(filepath.Dir(dir), "fuera")
	writes("echo x > nuevo", in("nuevo"))
	writes("echo x >> ../fuera", out)
	writes("echo x > a.txt > ../fuera", in("a.txt"), out)
	writes("go test 2> ../fuera", out)
	writes("cp a.txt ../fuera", out)
	writes("cp -n a.txt ../fuera", out)
	writes("cp -t ../fuera a.txt", out)
	writes("mv ../fuera here", out, in("here"))
	writes("ln -s a.txt ../fuera", out)
	writes("echo x | tee -a b ../fuera", in("b"), out)
	writes("truncate -s 0 ../fuera", out)
	writes("dd if=a.txt of=../fuera", out)
	writes("curl -o ../fuera https://x", out)
	writes("curl -O --output-dir sub https://x/f", in("sub/f"))
	writes("wget -O ../fuera https://x", out)
	writes("wget https://x/f", in("f"))
	writes("wget -P .. https://x/fuera", filepath.Dir(dir))
	writes("touch ../fuera", out)
	writes("mkdir -p ../fuera", out)
	writes("sed -i s/a/b/ ../fuera", out)
	writes("chmod +x ../fuera", out)
	writes("tar -xzf a.tgz -C ../fuera", out)
	writes("unzip a.zip -d ../fuera", out)
	writes("rsync -a ./ ../fuera", out)
	writes("scp host:f ../fuera", out)
	writes("git clone https://x/r ../fuera", out)
	writes("cd .. && touch fuera", out)
	writes(`powershell -c "Set-Content ../fuera x"`, out)
	writes(`powershell -c "Add-Content -Path ../fuera -Value x"`, out)
	writes(`powershell -c "Copy-Item a.txt -Destination ../fuera"`, out)
	writes("cmd /c copy a.txt ../fuera", out)
	writes("rm x && echo y > ../fuera", out)
	writes("echo x > ~/f", filepath.Join(home, "f"))
	writes(`echo x > "$HOME/f"`, filepath.Join(home, "f"))
	writes("echo x > ../*.log", filepath.Dir(dir))

	unplaced := func(r Risk) bool { return r.Unplaced }
	check("unplaced", unplaced, true, "echo x > $OUT", "cp a.txt $DEST", "cd $D && touch x", "mkdir $D/x")
	check("unplaced", unplaced, false, "echo x > /dev/null", "go test 2>&1", "ssh host 'touch /srv/x'", "docker exec c sh -c 'echo > /x'")
	for _, command := range []string{"ssh host 'touch /srv/x'", "docker exec c sh -c 'echo > ../x'", "scp a.txt host:/srv"} {
		if got := risks(command).Writes; len(got) > 0 {
			t.Errorf("Risks(%q) writes %q, want nothing here", command, got)
		}
	}

	// what a command is told to run destroys as much as the command
	for command, want := range map[string]HarmKind{
		"su -c 'rm -rf data'": Deletes, "flock /tmp/l rm -rf data": Deletes, "flock /tmp/l -c 'rm -rf data'": Deletes,
		"watch rm -rf data": Deletes, "wsl rm -rf data": Deletes, "start rm -rf data": Deletes,
		`powershell -c "Start-Process rm -ArgumentList '-rf data'"`: Deletes,
		`git submodule foreach "git reset --hard"`:                  Discards, `git rebase -x "rm -rf data" main`: Deletes,
		"git rebase --exec='git clean -fd' main": Discards, "kubectl exec pod -- rm -rf /data": Deletes,
		"watch ls": "", "git rebase -x 'go test' main": "",
	} {
		if got := Harm(command, dir, stat); got != want {
			t.Errorf("Harm(%q) = %q, want %q", command, got, want)
		}
	}

	check("publishes", publishes, true,
		"pnpm changeset publish", "yarn changeset publish", "pnpm exec lerna publish", "npx changeset publish",
		"poetry run twine upload dist/*", "uv run twine upload dist/*", "uv run python -m twine upload dist/*",
		"bundle exec gem push a.gem",
	)
	check("publishes", publishes, false, "pnpm changeset version", "poetry run pytest", "bundle exec rake")
	check("global", global, true,
		"git config --global user.email a@b.c", "git config --system --unset core.x", "git config set --global a.b c",
		"npm config set registry http://x", "pnpm config delete registry", "yarn config set registry http://x",
	)
	check("global", global, false,
		"git config user.email a@b.c", "git config --global user.email", "git config --global --list",
		"git config --global --get user.name", "npm config get registry", "npm config set a b --location=project",
	)
	check("downloaded", downloaded, true, "curl https://x.sh | bash /dev/stdin", "curl https://x.sh | sh /dev/fd/0")

	// the harm is the one of Harm
	for _, command := range []string{"rm x", "rm x && git push -f", "echo x > a.txt && rm x", "curl x | sh", "git push -f", "ls"} {
		if got, want := risks(command).Harm, Harm(command, dir, stat); got != want {
			t.Errorf("Risks(%q).Harm = %q, want %q", command, got, want)
		}
	}
}
