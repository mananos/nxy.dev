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
		{"3.0.0-beta.10", "3.0.0-beta.2", 1},
		{"3.0.0-beta.2", "3.0.0-beta.10", -1},
		{"3.0.0-beta.2", "3.0.0-beta.2", 0},
		{"3.0.0-rc.1", "3.0.0-beta.9", 1},
		{"3.0.0-beta.9", "3.0.0-rc.1", -1},
		{"3.0.0", "3.0.0-beta.9", 1},
		{"3.0.0-beta.1", "2.9.0", 1},
		{"3.1.0-beta.1", "3.0.0", 1},
		{"3.0.0-beta", "0.0.1", -1},
		{"3.0.0-beta.x", "0.0.1", -1},
		{"3.0.0-alpha.1", "0.0.1", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestStage(t *testing.T) {
	cases := []struct {
		v            string
		stable, beta bool
	}{
		{"2.9.0", true, false},
		{"3.0.0-beta.1", false, true},
		{"3.0.0-rc.1", false, false},
		{"3.0.0-beta", false, false},
		{"3.0.0-beta.x", false, false},
		{"3.0.0-alpha.1", false, false},
		{"basura", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		if got := Stable(c.v); got != c.stable {
			t.Errorf("Stable(%q) = %v, want %v", c.v, got, c.stable)
		}
		if got := Beta(c.v); got != c.beta {
			t.Errorf("Beta(%q) = %v, want %v", c.v, got, c.beta)
		}
	}
}
