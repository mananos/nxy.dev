package input

import (
	"slices"
	"testing"
)

func TestPaths(t *testing.T) {
	cases := []struct {
		system, text string
		want         []string
	}{
		{"windows", `C:\fotos\a.png`, []string{`C:\fotos\a.png`}},
		{"windows", "C:/fotos/a.jpg \r\n", []string{"C:/fotos/a.jpg"}},
		{"windows", `"C:\mis fotos\a.PNG"`, []string{`C:\mis fotos\a.PNG`}},
		{"windows", `"C:\a.png" "D:\b c.webp"`, []string{`C:\a.png`, `D:\b c.webp`}},
		{"windows", `C:\Users\O'Brien\a.png`, []string{`C:\Users\O'Brien\a.png`}},
		{"windows", `/c/Users/a.gif`, []string{`C:\Users\a.gif`}},
		{"windows", `'/c/mis fotos/a.png'`, []string{`C:\mis fotos\a.png`}},
		{"windows", `/c/mis\ fotos/a.png`, []string{`C:\mis fotos\a.png`}},
		{"windows", `file:///C:/mis%20fotos/a.png`, []string{`C:\mis fotos\a.png`}},
		{"windows", `~\a.png ~/b.jpeg`, []string{`~\a.png`, `~/b.jpeg`}},
		{"windows", `mirá C:\a.png`, nil},
		{"windows", `C:\a.png y`, nil},
		{"windows", `C:\a.txt`, nil},
		{"windows", `C:\a.png C:\b.txt`, nil},
		{"windows", `"C:\a.png`, nil},
		{"windows", `a.png`, nil},
		{"windows", `C:a.png`, nil},
		{"windows", `/home/u/a.png`, nil},
		{"windows", `\\servidor\c\a.png`, nil},
		{"windows", `"\\servidor\c\a.png"`, nil},
		{"windows", `//servidor/c/a.png`, nil},
		{"windows", `\\.\C:\a.png`, nil},
		{"windows", `\\?\C:\a.png`, nil},
		{"windows", `file://servidor/c/a.png`, nil},
		{"windows", `file:////servidor/c/a.png`, nil},
		{"windows", `file:///%5C%5Cservidor/a.png`, nil},
		{"windows", ``, nil},

		{"linux", `/home/u/a.png`, []string{`/home/u/a.png`}},
		{"linux", `'/home/u/a b.png' `, []string{`/home/u/a b.png`}},
		{"linux", `/home/u/a\ b.png`, []string{`/home/u/a b.png`}},
		{"linux", `'/home/u/it'\''s.png'`, []string{`/home/u/it's.png`}},
		{"linux", "\"/a b.png\"\n/c.gif", []string{`/a b.png`, `/c.gif`}},
		{"linux", `file:///home/u/a%20b.png`, []string{`/home/u/a b.png`}},
		{"linux", `file://localhost/a.png`, []string{`/a.png`}},
		{"linux", `~/a.jpeg`, []string{`~/a.jpeg`}},
		{"linux", `C:\a.png`, nil},
		{"linux", `\\servidor\a.png`, nil},
		{"linux", `file://servidor/a.png`, nil},
		{"linux", `mirá /a.png`, nil},
		{"linux", `/a.bmp`, nil},
	}
	for _, c := range cases {
		if got := Paths(c.text, c.system); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q gives %q, want %q", c.system, c.text, got, c.want)
		}
	}
}
