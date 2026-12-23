package pi

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// What follows repeats how Pi reads the path of a tool: a yes must be about the
// file Pi is going to touch.
var (
	oddSpaces = regexp.MustCompile("[\u00a0\u2000-\u200a\u202f\u205f\u3000]")
	// a drive as Git Bash, MSYS, Cygwin or WSL name it
	shellDrive = regexp.MustCompile(`(?i)^/(?:mnt/|cygdrive/)?([a-z])(?:/(.*))?$`)
)

var errPath = errors.New("no se puede saber qué archivo es")

// chatDir is the folder of the conversation as Pi resolves relative paths
// against it: outside Windows a process is told the real one.
func chatDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil || runtime.GOOS == "windows" {
		return abs, err
	}
	return realFile(abs)
}

// piPath is the absolute path Pi takes raw as, working in dir, which is absolute.
func piPath(dir, raw string) (string, error) {
	p := oddSpaces.ReplaceAllString(raw, " ")
	p = strings.TrimPrefix(p, "@")
	windows := runtime.GOOS == "windows"
	if m := shellDrive.FindStringSubmatch(p); windows && m != nil && !strings.Contains(p, `\`) {
		p = strings.ToUpper(m[1]) + `:\` + filepath.FromSlash(m[2])
	}
	switch {
	case p == "" || strings.ContainsRune(p, 0):
		return "", errPath
	case p == "~" || strings.HasPrefix(p, "~/") || windows && strings.HasPrefix(p, `~\`):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	case strings.HasPrefix(p, "file://"):
		var err error
		if p, err = fromFileURL(p); err != nil {
			return "", err
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	if volume := filepath.VolumeName(p); volume != "" {
		// "C:name" hangs from the folder only on its own drive
		if !strings.EqualFold(volume, filepath.VolumeName(dir)) {
			return "", errPath
		}
		p = p[len(volume):]
	} else if windows && p != "" && os.IsPathSeparator(p[0]) {
		return filepath.Join(filepath.VolumeName(dir)+`\`, p), nil
	}
	return filepath.Join(dir, p), nil
}

// fromFileURL takes only the addresses Go and Node read the same way.
func fromFileURL(raw string) (string, error) {
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r == '\\' }) {
		return "", errPath
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errPath
	}
	escaped := strings.ToLower(u.EscapedPath())
	windows := runtime.GOOS == "windows"
	if strings.Contains(escaped, "%2f") || windows && strings.Contains(escaped, "%5c") {
		return "", errPath
	}
	host := u.Host
	if strings.EqualFold(host, "localhost") {
		host = ""
	}
	if !windows {
		if host != "" {
			return "", errPath
		}
		return u.Path, nil
	}
	path := filepath.FromSlash(u.Path)
	switch {
	case host != "" && !strings.Contains(host, ":"):
		return `\\` + host + path, nil
	case host == "" && len(path) > 2 && path[2] == ':':
		return path[1:], nil
	}
	return "", errPath
}

// maxLinks is how many links one path may go through: more is a cycle.
const maxLinks = 40

// realFile is where the absolute path leads once every link on the way is
// followed, whether or not what it names exists: a broken link leads to where
// its file would be made.
func realFile(path string) (string, error) {
	root := func(p string) (string, []string) {
		volume := filepath.VolumeName(p)
		return volume + string(filepath.Separator), strings.Split(filepath.ToSlash(p[len(volume):]), "/")
	}
	real, rest := root(filepath.Clean(path))
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..": // of the target of a link
			real = filepath.Dir(real)
			continue
		}
		next := filepath.Join(real, part)
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			real = next
			continue
		}
		if err != nil {
			return "", err
		}
		// a junction of Windows is irregular, and so are reparse points that
		// lead nowhere else, as those of files kept in the cloud
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			real = next
			continue
		}
		target, err := os.Readlink(next)
		if info.Mode()&fs.ModeSymlink == 0 && errors.Is(err, syscall.ENOENT) {
			real = next
			continue
		}
		if err != nil {
			return "", err
		}
		if links++; links > maxLinks {
			return "", errPath
		}
		if !filepath.IsAbs(target) {
			switch {
			case filepath.VolumeName(target) != "":
				return "", errPath
			case target != "" && os.IsPathSeparator(target[0]):
				target = filepath.VolumeName(real) + target
			default: // from the folder of the link
				rest = slices.Concat(strings.Split(filepath.ToSlash(target), "/"), rest)
				continue
			}
		}
		from, parts := root(target)
		real, rest = from, slices.Concat(parts, rest)
	}
	return real, nil
}

// pathKey is the same for two paths that name the same file: Windows ignores
// capitals.
func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// within reports whether the real path is in the real folder.
func within(dir, path string) bool {
	dir, path = pathKey(dir), pathKey(path)
	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
