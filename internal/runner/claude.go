package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// lookPath is swapped by the tests.
var lookPath = exec.LookPath

// Request is one isolated claude -p run.
type Request struct {
	Prompt  string // goes in by stdin
	System  string
	Model   string
	Effort  string
	Repos   []string // the only folders claude may read
	Timeout time.Duration
}

// childEnv: 5 minute cache, no auto memory, and the variables of a parent session or
// of the user's setup blanked (a later entry wins over the inherited one).
var childEnv = []string{
	"FORCE_PROMPT_CACHING_5M=1",
	"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
	"ENABLE_PROMPT_CACHING_1H=",
	"CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=",
	"CLAUDECODE=",
	"CLAUDE_CODE_ENTRYPOINT=",
	"CLAUDE_CODE_SESSION_ID=",
}

func args(r Request) []string {
	a := []string{
		"--print", "--output-format", "json", "--restricted",
		"--tools", "Read,Grep,Glob", "--permission-mode", "dontAsk",
		"--setting-sources=", "--strict-mcp-config", "--disable-slash-commands",
		"--no-session-persistence",
	}
	if r.Model != "" {
		a = append(a, "--model", r.Model)
	}
	if r.Effort != "" {
		a = append(a, "--effort", r.Effort)
	}
	if r.System != "" {
		a = append(a, "--system-prompt", r.System)
	}
	if len(r.Repos) > 0 {
		a = append(a, "--add-dir")
		a = append(a, r.Repos...)
	}
	return a
}

// removeTemp retries for up to 5s: on Windows a process of the killed tree may still be
// exiting, and a folder that is someone's working directory can't be removed.
func removeTemp(dir string) {
	deadline := time.Now().Add(5 * time.Second)
	for os.RemoveAll(dir) != nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
}

// Run executes claude -p without tools beyond Read, Grep and Glob, settings or
// CLAUDE.md, from an empty temporary folder. No child outlives the call.
func Run(ctx context.Context, r Request) (Result, error) {
	bin, err := lookPath("claude")
	if err != nil {
		return Result{}, &Error{Kind: NoClaude, Msg: err.Error()}
	}
	dir, err := os.MkdirTemp("", "nxy-claude-")
	if err != nil {
		return Result{}, &Error{Kind: Other, Msg: err.Error()}
	}
	defer removeTemp(dir)
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	tr, err := platform.RunTree(ctx, platform.TreeSpec{
		Dir: dir, Argv: append([]string{bin}, args(r)...), Env: childEnv, Stdin: r.Prompt, Keep: 4 << 20,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return Result{}, &Error{Kind: Timeout}
		case errors.Is(err, context.Canceled):
			return Result{}, &Error{Kind: Canceled}
		}
		return Result{}, &Error{Kind: Other, Msg: err.Error()}
	}
	res, raw, ok := parse(tr.Stdout)
	if tr.Exit != 0 || !ok || raw.IsError {
		text := raw.Result
		if text == "" {
			text = tr.Stderr
		}
		return Result{}, &Error{Kind: classify(text), Msg: text}
	}
	return res, nil
}
