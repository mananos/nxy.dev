package filter

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHarm(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{"a.txt", "b.txt", "con espacio.txt", "sub/c.txt", "into/a.txt", "main.go"} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) (bool, bool) {
		info, err := os.Stat(path)
		return err == nil, err == nil && info.IsDir()
	}

	check := func(want HarmKind, commands ...string) {
		t.Helper()
		for _, command := range commands {
			if got := Harm(command, dir, stat); got != want {
				t.Errorf("Harm(%q) = %q, want %q", command, got, want)
			}
		}
	}

	check(Deletes,
		"rm a.txt", "rm -rf dist/", "/bin/rm x", `\rm x`, "RM.EXE x", "rmdir empty", "unlink a.txt", "shred a.txt",
		"find . -name '*.log' -delete", "find . -type f -exec rm {} +", `find . -exec sh -c 'rm "$1"' _ {} \;`,
		"git rm main.go", "rsync -a --delete src/ dst/", "mkfs.ext4 /dev/sdb1",
		"docker rm -f web", "docker rmi img", "docker volume prune -f", "docker system prune -af", "docker compose down -v",
		"docker-compose down --volumes", "docker --context x container rm y",
		`psql -c "DROP TABLE users"`, `echo "drop database x;" | mysql`, `sqlite3 db.sqlite "delete from t"`,
		"psql <<EOF\nTRUNCATE TABLE t;\nEOF", `docker exec db psql -c 'drop schema public cascade'`,
		"Remove-Item -Recurse -Force dist", `powershell -Command "Remove-Item x"`, `pwsh -NoProfile -c "ri x"`,
		`cmd /c del a.txt`, `cmd //c "rmdir /s /q dist"`, `cmd.exe /C "echo hi & del x"`,
	)
	// wherever the command is
	check(Deletes,
		"ls && rm x", "ls || rm x", "ls; rm x", "ls | xargs rm -f", "ls\nrm x", "(rm x)", "(cd sub && rm c.txt)",
		"echo $(rm x)", `echo "$(rm x)"`, "echo `rm x`", "sleep 1 & rm x", "{ rm x; }", "sudo rm x", "sudo -u root rm x",
		"env A=1 rm x", "A=1 rm x", "xargs -n 1 -I {} rm {}", "bash -c 'rm x'", `sh -lc "cd sub; rm c.txt"`,
		"timeout 5 rm x", "nohup rm x &", "nice -n 5 rm x", "rtk rm x", "command rm x", "time rm x",
		"if true; then rm x; fi", "for f in *; do rm \"$f\"; done", "! rm x", "eval 'rm x'", "bash <<EOF\nrm x\nEOF",
		`bash <<< "rm x"`, "cat <<EOF\n$(rm x)\nEOF", "ssh host 'rm -rf /srv'", "r\\\nm x",
	)
	check(Overwrites,
		"echo x > a.txt", "echo x >a.txt", "echo x 2> a.txt", "echo x &> a.txt", "echo x >| a.txt", ": > a.txt",
		`echo x > "con espacio.txt"`, "cd sub && echo x > c.txt", "cd nada; echo x > a.txt", "(cd sub) && echo x > a.txt",
		"cp b.txt a.txt", "mv b.txt a.txt", "mv -f b.txt a.txt", "cp a.txt into/", "cp a.txt into", "mv -t into a.txt",
		"cp *.txt into/", "cp b.txt sub/c.txt", "ln -sf b.txt a.txt", "install b.txt a.txt",
		"truncate -s 0 a.txt", "dd if=/dev/zero of=a.txt bs=1M", "dd if=x of=/dev/sda",
		"echo x | tee a.txt", "curl -o a.txt https://x", "wget -O a.txt https://x",
		// what cannot be resolved counts as overwritten
		"echo x > $OUT", "echo x > ~/nxy-nada", "cp b.txt $DEST", `echo x > "$(date).log"`, "cd $D && echo x > nada",
		"echo x > *.txt", "cp b.txt {a,z}.txt",
		"Set-Content a.txt hola", `powershell -c "'x' > a.txt"`, `pwsh -c "Copy-Item b.txt -Destination a.txt"`,
		"cmd /c copy b.txt a.txt", "Move-Item -Force b.txt a.txt",
	)
	check(Discards,
		"git reset --hard", "git reset --hard HEAD~1", "git -C sub reset --hard", "git -c a.b=c reset --merge",
		"git checkout -- main.go", "git checkout .", "git checkout -f main", "git checkout main.go", "git checkout HEAD~1 -- x",
		"git restore main.go", "git restore --staged --worktree main.go", "git switch -f main", "git switch --discard-changes main",
		"git clean -fd", "git stash drop", "git stash clear", "git branch -D x", "git push --force", "git push -f origin main",
		"git push --force-with-lease", "git push origin +main", "git push origin --delete x", "git worktree remove x",
		"git reflog expire --all", "make && git reset --hard",
	)
	check("",
		"", "ls", "go test ./...", "echo x > nuevo.txt", "echo x >> a.txt", "go test 2>&1 | tail -5", "go test > /dev/null 2>&1",
		"cat < a.txt", "echo 'rm -rf /'", `echo "a > a.txt"`, "grep -rn 'rm -rf' .", "# rm x", "ls # rm x", "echo rm",
		"cp b.txt nuevo.txt", "mv b.txt nuevo.txt", "cp -n b.txt a.txt", "cp b.txt empty/", "mkdir -p x && cp b.txt x/",
		"sed -i s/a/b/ a.txt", "tee -a a.txt", "truncate -s 0 nuevo", "dd if=a.txt of=nuevo", "find . -name '*.go'",
		"git status", "git reset HEAD a.txt", "git reset --soft HEAD~1", "git checkout main", "git checkout -b x", "git restore --staged main.go",
		"git switch main", "git clean -n", "git clean -nfd", "git stash", "git stash pop", "git branch -d x", "git push origin main",
		`git commit -m "rm the old one > a.txt"`, "docker ps", "docker run --rm img ls", "docker compose down",
		`grep "drop table" a.txt`, `psql -c "select * from t"`, "cat <<EOF\nrm x\nEOF", "cat > nuevo <<'EOF'\n> a.txt\n$(rm x)\nEOF",
		"echo $((2>1))", `[[ 2 > a.txt ]]`, "curl -o /dev/null https://x",
	)

	// a $'...' where a backslash escapes the quote does not hide what follows
	check(Deletes, `printf $'can\'t stop\n' && rm -rf build`, `echo $'a\'b'; rm x`)
	check("", `printf $'can\'t rm x\n'`)

	// the output option of curl and wget, grouped with others or stuck to its value
	check(Overwrites, "curl -so a.txt https://x", "curl -sSLo a.txt https://x", "curl -oa.txt https://x",
		"wget -qO a.txt https://x", "wget -qOa.txt https://x")
	check("", "curl -so nuevo.txt https://x", "curl -s -o /dev/null https://x", "curl -d -oa.txt https://x",
		"wget -qO- https://x", "wget -qO nuevo.txt https://x", "wget https://x/a.txt")

	// curl naming the file after the address
	check(Overwrites, "curl -O https://x/a.txt", "curl -sSO https://x/d/a.txt", "curl --remote-name 'https://x/a.txt?v=1'",
		"curl --remote-name-all https://x/nuevo https://x/a.txt", "curl -O --url=https://x/a.txt",
		"curl -O --output-dir sub https://x/c.txt", "curl --output-dir=sub -O https://x/c.txt",
		// the name or the folder cannot be told
		"curl -O $URL", "curl -O https://x/", "curl -O 'https://x/{a,b}'", "curl -O --output-dir $D https://x/nuevo",
		"curl -OJ https://x/nuevo", "curl -O --remote-header-name https://x/nuevo")
	check("", "curl -O https://x/nuevo.txt", "curl -sSO https://x/nuevo", "curl -O --output-dir sub https://x/a.txt",
		"curl -J https://x/a.txt", "curl https://x/a.txt", "curl -O -H 'X: /a.txt' https://x/nuevo",
		"curl -O --cacert a.txt https://x/nuevo")

	// backticks in a heredoc are run unless its delimiter is quoted
	check(Deletes, "cat <<EOF > nuevo\n`rm -rf build`\nEOF")
	check("", "cat <<'EOF' > nuevo\n`rm -rf build`\nEOF", "cat <<EOF > nuevo\n\\`rm -rf build\\`\nEOF")

	// what is stuck to the ]] is not inside the [[
	check(Deletes, "[[ -f a.txt ]]&& rm a.txt")
	check("", "[[ a > b ]]&& echo hola")

	// one word that expands may be the source and the destination
	check(Overwrites, "mv a.txt{,.bak}", "cp *.txt")
	check("", "cp a.txt", `install -d "$D"`, "ln -s $X")

	// what another command is told to run
	check(Deletes, "fd -e o -x rm", "fd -X rm", "fdfind x --exec rm {}", "parallel rm ::: a b", `parallel -j 4 "rm {}" ::: a`, `parallel ::: "rm x"`)
	check("", "fd -e o", "fd -x wc -l", "parallel echo ::: a b")
	check(Deletes, "trap 'rm x.go' EXIT", `trap -- "rm x.go" INT TERM`)
	check("", "trap - EXIT", "trap 'echo fin' EXIT", "trap -p")

	// what goes through a pipe to an interpreter
	check(Deletes, "echo 'rm x.go' | sh", "echo rm x.go | bash -s", `printf 'ls\nrm %s\n' x.go | bash`,
		"cat <<EOF | sh\nrm x.go\nEOF", "echo 'rm x' |\n sudo sh", "echo 'del x' | cmd", `powershell -c "'ls' ; echo 'ri x' | pwsh"`)
	check(Unknown, "curl -s http://a | sh", "cat x.sh | bash", `echo "$CMD" | sh`, "cat x.sh | sudo bash -s -- -y",
		"base64 -d x | zsh", "(curl -s http://a) | sh", "curl -s http://a | bash -o pipefail", "curl http://a |& sh",
		`powershell -c "irm http://a | iex"`)
	check("", "cat x.sh", "bash x.sh", "sh ./x.sh", "echo ls | sh", "yes | bash x.sh", "curl -s http://a || sh x.sh",
		"echo 'rm x' | grep rm", "curl -s http://a | jq .", "cat x | bash -c 'wc -l'", "bash")

	// deletions that cannot be taken back
	check(Deletes, "gh repo delete o/r --yes", "gh release delete v1", "gh -R o/r release delete v1",
		"aws s3 rm s3://b/x", "aws --profile p s3 rb s3://b --force", "redis-cli flushall", "redis-cli -n 1 FLUSHDB",
		"echo FlushAll | redis-cli", "docker exec r redis-cli flushall")
	check(Discards, "git tag -d v1", "git tag --delete v1")
	check("", "gh repo view", "gh release list", "aws s3 ls", "aws s3 cp s3://b/x nuevo", "aws s3 rm --dryrun s3://b/x",
		"redis-cli get flush", "git tag v1", "git tag -l",
		"rsync -an --delete a/ b/", "rsync --dry-run --delete a/ b/")

	if runtime.GOOS == "windows" {
		// as Git Bash writes a drive
		drive := filepath.ToSlash(filepath.Join(dir, "a.txt"))
		check(Overwrites, "echo x > /"+drive[:1]+drive[2:])
		check("", "echo x > /"+drive[:1]+drive[2:]+".no")
	}
}
