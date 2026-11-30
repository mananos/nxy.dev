package version

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.3.0", "2.2.2", 1},
		{"2.2.2", "2.3.0", -1},
		{"2.3.0", "2.3.0", 0},
		{"2.10.0", "2.9.0", 1},
		{"2.0.0-rc.2", "2.0.0-rc.1", 1},
		{"2.0.0-rc.1", "2.0.0", -1},
		{"2.0.0", "2.0.0-rc.9", 1},
		{"basura", "0.0.1", -1},
		{"0.0.1", "basura", 1},
		{"", "2.0.0", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
