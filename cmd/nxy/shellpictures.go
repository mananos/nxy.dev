package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	// shellPicturesPrefix starts the name of the folders of the images opened.
	shellPicturesPrefix = "nxy-shell-image-"
	// shellPicturesStale is how old one is when it was surely left behind.
	shellPicturesStale = 24 * time.Hour
)

// pictureExtensions are those of the types of image there are.
var pictureExtensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// shellViewed are the files of the project with the viewer of images.
type shellViewed struct {
	shellProject
	*shellPictures
}

// shellPictures opens images with the viewer of the system, from a temporary
// folder only of the person, which Close removes.
type shellPictures struct {
	temp, system string // where the folder is made, and the GOOS
	env          func(string) string
	found        func(string) bool
	open         func(path string) error

	mu     sync.Mutex // each image is opened apart
	dir    string     // made for the first one
	n      int
	swept  bool
	closed bool
}

func newShellPictures() *shellPictures {
	return &shellPictures{
		temp: os.TempDir(), system: runtime.GOOS, env: os.Getenv, open: platform.OpenFile,
		found: func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		},
	}
}

// OpenImage writes image to a file, with the extension of its type and not of its
// name, and opens it. It does not wait for the viewer.
func (p *shellPictures) OpenImage(image chat.Image) error {
	switch {
	case p.env("SSH_TTY") != "" || p.env("SSH_CONNECTION") != "":
		return words.NewFault("shell.image.remote") // it would open on the other machine
	case p.system == "linux" && p.env("DISPLAY") == "" && p.env("WAYLAND_DISPLAY") == "":
		return words.NewFault("shell.image.no_display")
	case p.system == "linux" && !p.found("xdg-open"):
		return words.NewFault("shell.image.no_program", "program", "xdg-open")
	}
	path, err := p.write(image)
	if err == nil {
		err = p.open(path)
	}
	if err != nil {
		return words.NewFault("shell.image.unopened", "why", err.Error())
	}
	return nil
}

func (p *shellPictures) write(image chat.Image) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ext := pictureExtensions[image.Type]
	switch {
	case p.closed:
		return "", os.ErrClosed
	case ext == "":
		return "", fmt.Errorf("%q", image.Type)
	}
	if !p.swept {
		p.swept = true
		p.sweep()
	}
	// a long session may have lost it to another one that found it old
	if _, err := os.Stat(p.dir); p.dir == "" || err != nil {
		dir, err := os.MkdirTemp(p.temp, shellPicturesPrefix+"*")
		if err != nil {
			return "", err
		}
		p.dir = dir
	}
	p.n++
	path := filepath.Join(p.dir, fmt.Sprintf("image-%d%s", p.n, ext))
	return path, os.WriteFile(path, image.Data, 0o600)
}

// sweep removes the folders that were left behind. One of another person cannot
// be removed, and a link is not followed.
func (p *shellPictures) sweep() {
	entries, err := os.ReadDir(p.temp)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), shellPicturesPrefix) {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > shellPicturesStale {
			_ = os.RemoveAll(filepath.Join(p.temp, e.Name())) // the next time, if it cannot now
		}
	}
}

// Close removes the folder; nothing is opened after.
func (p *shellPictures) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.dir != "" {
		// a viewer may hold a file: what stays goes with the old ones
		_ = os.RemoveAll(p.dir)
	}
}
