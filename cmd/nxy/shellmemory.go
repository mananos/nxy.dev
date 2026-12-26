package main

import (
	"context"
	"errors"

	"github.com/mananos/nxy.dev/v2/internal/app/brief"
	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// brief cannot import adapters: the store meets the port here.
var _ brief.Store = (*sqlite.Store)(nil)

// shellMemory is the memory of the repo of dir, the one the plugin uses.
func shellMemory(dir string) brief.Memory {
	return brief.Memory{Repo: platform.RepoKey(dir), Open: openShellMemory}
}

// viewedMemory is the memory as /memory asks for it.
type viewedMemory struct{ brief.Memory }

var _ shell.Memory = viewedMemory{}

func (m viewedMemory) List(ctx context.Context) (shell.Memories, error) {
	l, err := m.Memory.List(ctx)
	return shell.Memories(l), err
}

// repoMemory is the memory the tools of Pi work on. The files the model names
// are those of the folder of the chat, and are saved from the root of the repo.
type repoMemory struct {
	brief.Memory
	dir string
}

var _ pi.Memory = repoMemory{}

func (m repoMemory) Learn(ctx context.Context, text string, files []string) (memory.Learning, error) {
	return m.Memory.Learn(ctx, text, repoRelative(m.dir, files))
}

// toolMemory is the memory the tools of a chat of dir work on; nil when it
// cannot be used, which leaves Pi without the tools.
func toolMemory(m brief.Memory, dir string) pi.Memory {
	if m.Open == nil || reachMemory(m) != nil {
		return nil
	}
	return repoMemory{Memory: m, dir: dir}
}

// openShellMemory opens the database of the plugin, which it never migrates.
func openShellMemory(ctx context.Context) (brief.Store, error) {
	path, err := platform.DBPath()
	if err != nil {
		return nil, err
	}
	s, err := sqlite.OpenShared(ctx, path, nil)
	switch {
	case errors.Is(err, sqlite.ErrSchemaNewer):
		return nil, brief.ErrNewer
	case errors.Is(err, sqlite.ErrSchemaOlder):
		return nil, brief.ErrOlder
	case err != nil:
		return nil, err
	}
	return s, nil
}

// reachMemory reports why the memory cannot be used, if it cannot.
func reachMemory(m brief.Memory) error {
	if m.Open == nil {
		return nil
	}
	s, err := m.Open(context.Background())
	if err != nil {
		return err
	}
	return s.Close()
}

// memoryNotice is what is said of a memory that cannot be used; empty for one
// that can.
func memoryNotice(said *words.Words, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, brief.ErrNewer), errors.Is(err, brief.ErrOlder):
		return said.Error(err)
	}
	return said.Say("shell.memory.unread", "cause", said.Error(err))
}
