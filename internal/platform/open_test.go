package platform

import (
	"errors"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// TestOpenAsking: what is asked of Windows to open a file and what is done with
// each answer. Nothing is opened.
func TestOpenAsking(t *testing.T) {
	const path = `C:\Users\José Pérez\mis planes\plan.md`
	open := []string{"", path, ""}
	ask := []string{"", filepath.Join("system", "rundll32.exe"), "shell32.dll,OpenAs_RunDLL " + path}
	denied, none := error(syscall.Errno(5)), error(syscall.Errno(1155))
	for name, c := range map[string]struct {
		answers []error // to each try
		asked   [][]string
		want    error
	}{
		"opened":                  {[]error{nil}, [][]string{open}, nil},
		"no program, by Windows":  {[]error{none, nil}, [][]string{open, ask}, nil},
		"no program, by the code": {[]error{syscall.Errno(31), nil}, [][]string{open, ask}, nil},
		"another failure":         {[]error{denied}, [][]string{open}, denied},
		"not even asking":         {[]error{none, denied}, [][]string{open, ask}, denied},
	} {
		var asked [][]string
		err := openAsking(path, "system", func(verb, file, args string) error {
			asked = append(asked, []string{verb, file, args})
			return c.answers[len(asked)-1]
		})
		if !slices.EqualFunc(asked, c.asked, slices.Equal) || !errors.Is(err, c.want) {
			t.Errorf("%s: asked %q, err %v", name, asked, err)
		}
	}
	if err := OpenFile(""); err == nil {
		t.Error("nothing was opened without an error")
	}
}
