package claudecode

import "os"

// ProjectDir is the project folder Claude Code announces in CLAUDE_PROJECT_DIR, as given; empty if unset.
func ProjectDir() string {
	return os.Getenv("CLAUDE_PROJECT_DIR")
}
