package kit

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/download"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// NodeVersion is the Node that is installed.
const NodeVersion = "24.24.0"

const (
	nodeOrigin      = "https://nodejs.org/dist"
	downloadTimeout = 10 * time.Minute
	maxArchive      = 256 << 20
)

// sums are the SHA-256 of the archives of NodeVersion, of its SHASUMS256.txt.
// They change with it.
var sums = map[string]string{
	"node-v24.24.0-darwin-arm64.tar.gz": "a729e07b7a04780eaf657544ab0a6d6c25a64a06f835cbc4caf50d9fe4126e14",
	"node-v24.24.0-darwin-x64.tar.gz":   "584e8ea7a28ae61bd74d550c23883026b6febf7c0def35588a0ff62128875272",
	"node-v24.24.0-linux-arm64.tar.gz":  "b6f6681e3560e4d61ffbcd6686e25640624276f4b6b28015647bbeee0fb9a5a8",
	"node-v24.24.0-linux-x64.tar.gz":    "dde10a3a9dc4b3a942ecd0aef322dd9ed3ad869eebe7988cfba8101efd6ea937",
	"node-v24.24.0-win-arm64.zip":       "e182bd1026a6811c5ef22d8380dcc0bbb78006f752ee911f830f9b418e0da22f",
	"node-v24.24.0-win-x64.zip":         "97cde0e6f2bfc44422cdb37ea507ca06f257b8bd70852ee532d44684e46561fc",
}

// Node is an installed Node and the npm it brings.
type Node struct {
	Exe string
	NPM string // npm-cli.js, run with Exe: its shims would put a shell between
}

// Origin is where Node is downloaded from.
func (k Kit) Origin() string {
	if k.NodeURL != "" {
		return k.NodeURL
	}
	return nodeOrigin
}

// NodeExe is where the Node of the Kit is, or would be.
func (k Kit) NodeExe() string { return k.nodeIn(k.Folder("node", NodeVersion)).Exe }

func (k Kit) nodeIn(folder string) Node {
	if k.system() == "windows" {
		return Node{filepath.Join(folder, "node.exe"), filepath.Join(folder, "node_modules", "npm", "bin", "npm-cli.js")}
	}
	return Node{filepath.Join(folder, "bin", "node"), filepath.Join(folder, "lib", "node_modules", "npm", "bin", "npm-cli.js")}
}

// archive is the name Node gives to what it publishes for this system.
func (k Kit) archive() (string, bool) {
	arch := k.Arch
	if arch == "" {
		arch = runtime.GOARCH
	}
	arch = map[string]string{"amd64": "x64", "arm64": "arm64"}[arch]
	system, ext := k.system(), ".tar.gz"
	switch system {
	case "windows":
		system, ext = "win", ".zip"
	case "linux", "darwin":
	default:
		return "", false
	}
	return "node-v" + NodeVersion + "-" + system + "-" + arch + ext, arch != ""
}

// Node leaves NodeVersion installed and returns it.
func (k Kit) Node(ctx context.Context) (node Node, err error) {
	defer func() { err = cancelled(ctx, err) }()
	unlock, err := k.lock()
	if err != nil {
		return Node{}, err
	}
	defer unlock()
	return k.node(ctx)
}

// node is Node with the lock taken.
func (k Kit) node(ctx context.Context) (Node, error) {
	name, ok := k.archive()
	if !ok {
		return Node{}, words.NewFault("kit.system", "system", k.system())
	}
	final := k.nodeIn(k.Folder("node", NodeVersion))
	if nodeStarts(ctx, final) == nil {
		return final, nil
	}
	tmp, done, err := k.temp()
	if err != nil {
		return Node{}, err
	}
	defer done()
	file := filepath.Join(tmp, name)
	if err := k.fetch(ctx, name, file); err != nil {
		return Node{}, err
	}
	made := filepath.Join(tmp, "node")
	if err := unpack(ctx, file, made); err != nil {
		return Node{}, saving(err)
	}
	if err := nodeStarts(ctx, k.nodeIn(made)); err != nil {
		return Node{}, words.NewFault("kit.run").Because(err)
	}
	if err := k.place(made, tmp, "node", NodeVersion); err != nil {
		return Node{}, err
	}
	k.prune("node", NodeVersion)
	return final, nil
}

// nodeStarts checks that node runs, is the expected one and has its npm.
func nodeStarts(ctx context.Context, n Node) error {
	if _, err := os.Stat(n.NPM); err != nil {
		return err
	}
	out, err := run(ctx, "", n.Exe, "--version")
	if err == nil && out != "v"+NodeVersion {
		err = fmt.Errorf("%q", out)
	}
	return err
}

// fetch downloads the archive name into file and checks its sum.
func (k Kit) fetch(ctx context.Context, name, file string) error {
	want := k.Sums
	if want == nil {
		want = sums
	}
	f, err := os.Create(file)
	if err != nil {
		return saving(err)
	}
	defer f.Close()
	sum := sha256.New()
	address := strings.TrimSuffix(k.Origin(), "/") + "/v" + NodeVersion + "/" + name
	o := download.Options{Timeout: downloadTimeout, Transport: k.Transport}
	if err := download.Get(ctx, o, address, io.MultiWriter(f, sum), maxArchive); err != nil {
		return words.NewFault("kit.cut").Because(err)
	}
	if err := f.Close(); err != nil {
		return saving(err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != want[name] {
		return words.NewFault("kit.sum")
	}
	return nil
}

// unpack leaves in into what is inside the top folder of a zip or a tar.gz.
// Links are neither made nor followed, and a name that leads out of the folder
// ends it.
func unpack(ctx context.Context, archive, into string) error {
	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}
	entry := func(name string, mode fs.FileMode, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("%q", name)
		}
		_, rest, _ := strings.Cut(path.Clean(name), "/")
		if rest == "" {
			return nil
		}
		to := filepath.Join(into, filepath.FromSlash(rest))
		if mode.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm()|0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, content)
		return errors.Join(err, f.Close())
	}
	if strings.HasSuffix(archive, ".zip") {
		return unzip(archive, entry)
	}
	return untar(archive, entry)
}

type unpacked func(name string, mode fs.FileMode, content io.Reader) error

func unzip(archive string, entry unpacked) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		mode := f.Mode()
		if !mode.IsRegular() && !mode.IsDir() {
			continue
		}
		content, err := f.Open()
		if err != nil {
			return err
		}
		err = entry(f.Name, mode, content)
		content.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func untar(archive string, entry unpacked) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	g, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for r := tar.NewReader(g); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			continue
		}
		if err := entry(h.Name, h.FileInfo().Mode(), r); err != nil {
			return err
		}
	}
}
