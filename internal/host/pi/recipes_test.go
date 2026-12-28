package pi

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestRecipes(t *testing.T) {
	for _, tt := range []struct {
		name, makefile, goal, want string
		sure                       bool
		assigned                   []string
	}{
		{"prefixes and continuations", "release:\n\t@-git push \\\n\t--force\n", "release", "git push --force", true, nil},
		{"the default target and its dependencies", "all: build\n\techo done\nbuild:\n\tgo build\nother:\n\trm x\n", "", "go build\necho done", true, nil},
		{"variables", "GO ?= go\nFLAGS := -v\ntest:\n\t$(GO) test $(FLAGS) $@\n", "test", "go test -v test", true, nil},
		{"what the command gives", "F =\np:\n\tgit push $(F)\n", "p", "git push --force", true, []string{"F=--force"}},
		{"a pattern", "a: x.o\n\techo a\n%.o:\n\techo $*\n", "a", "echo x\necho a", true, nil},
		{"another shell", "SHELL := python3\na:\n\techo\n", "a", "echo", false, nil},
		{"a function that runs a text", "a:\n\t$(call x,y)\n", "a", "${FN}", false, nil},
		{"no such target", "a:\n\techo\n", "b", "", false, nil},
	} {
		got, sure := makeRecipes(tt.makefile, tt.goal, tt.assigned)
		if strings.Join(got, "\n") != tt.want || sure != tt.sure {
			t.Errorf("%s: %q, %v", tt.name, got, sure)
		}
	}
	got, sure := justRecipes("v := \"x\"\nrelease *flags: build\n    @git push {{flags}} {{v}}\nbuild:\n    go build\nother:\n    rm x\n", "release", nil, []string{"--force"})
	if strings.Join(got, "\n") != "go build\ngit push --force x" || !sure {
		t.Errorf("justfile: %q, %v", got, sure)
	}
}

func TestReviewRecipes(t *testing.T) {
	c, _ := reviewing(t, Options{})
	dir := c.s.opts.Dir
	writeFile(t, filepath.Join(dir, "Makefile"), strings.Join([]string{
		"release:", "\t@git push \\", "\t\t--force",
		"publish:", "\t-npm publish",
		"clean:", "\trm -rf dist",
		"all: clean", "\techo all",
		"test: ## sane", "\t@echo sane",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"postinstall":"rm -rf data"}}`)
	writeFile(t, filepath.Join(dir, "clean.ps1"), "Remove-Item -Recurse -Force src\n")
	writeFile(t, filepath.Join(dir, "clean.bat"), "@echo off\r\nif exist src rmdir /s /q src\r\n")
	writeFile(t, filepath.Join(dir, "latin.sh"), "# borr\xf3\nrm -rf src\n")
	writeFile(t, filepath.Join(dir, "force.sh"), "git push --force\n")

	for _, tt := range []struct {
		command string
		harm    chat.Harm
		risk    chat.Risk
	}{
		{"make publish", "", chat.RiskPublish},
		{"make clean", chat.HarmDelete, ""},
		{"make all", chat.HarmDelete, ""},
		{"npm install", chat.HarmDelete, ""},
		{"pwsh -File clean.ps1", chat.HarmDelete, ""},
		{"cmd /c clean.bat", "", ""},
		{"bash latin.sh", chat.HarmDelete, ""},
	} {
		c.runCall("bash", bashInput(tt.command))
		if c.count(chat.Question) == 0 || !c.chat.Turn.Running {
			t.Fatalf("%s ran: %q", tt.command, c.verdicts())
		}
		q := c.openAsk()
		if tt.command != "cmd /c clean.bat" && (q.Harm != tt.harm || q.Risk != tt.risk) {
			t.Errorf("%s: %+v", tt.command, q)
		}
		c.refuse()
	}
	for _, command := range []string{"make release", "./missing.sh; bash force.sh", "bash force.sh && ./missing.sh"} {
		c.runCall("bash", bashInput(command))
		if !strings.Contains(c.last(), `"allow":false`) || c.chat.Turn.Running {
			t.Errorf("%s was not blocked: %q", command, c.verdicts())
		}
	}
	if got := c.orders(); len(got) != 0 {
		t.Fatalf("orders = %+v", got)
	}
	before := c.count(chat.Question)
	c.runCall("bash", bashInput("make test"))
	if got := c.orders(); c.count(chat.Question) != before || len(got) != 1 {
		t.Errorf("orders = %+v, verdicts = %q", got, c.verdicts())
	}
}
