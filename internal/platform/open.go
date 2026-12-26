package platform

import (
	"errors"
	"path/filepath"
	"syscall"
)

// OpenFile opens path with the system's default program and does not wait for it.
// One that cannot be opened is an error, which may take a while to know; out of
// Windows, only if the opener fails within a moment.
func OpenFile(path string) error {
	if path == "" {
		return errors.New("no hay nada para abrir")
	}
	return openPath(path)
}

// openCommand is the argv that opens path on a GOOS that is not Windows.
func openCommand(goos, path string) []string {
	if goos == "darwin" {
		return []string{"open", path}
	}
	return []string{"xdg-open", path}
}

// What Windows answers when no program opens that kind of file: the code of
// ShellExecute (SE_ERR_NOASSOC) or ERROR_NO_ASSOCIATION.
const (
	noAssociation     = syscall.Errno(31)
	noAssociationLast = syscall.Errno(1155)
)

// openAsking opens path as Windows does, with execute, which is ShellExecute:
// by its association and, with none, letting Windows ask which program. system
// is the folder of Windows where rundll32 is, named whole so that one of the
// folder one is in is never run.
func openAsking(path, system string, execute func(verb, file, args string) error) error {
	err := execute("", path, "")
	if !errors.Is(err, noAssociation) && !errors.Is(err, noAssociationLast) {
		return err
	}
	// it takes all the rest of the line as the path, without quotes
	return execute("", filepath.Join(system, "rundll32.exe"), "shell32.dll,OpenAs_RunDLL "+path)
}
