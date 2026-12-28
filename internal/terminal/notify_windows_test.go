package terminal

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestTones: each tone is a WAV of its own, whole and kept; an unknown one is
// the soft one.
func TestTones(t *testing.T) {
	names := []string{"soft", "low", "double"}
	for i, name := range names {
		w := wave(name)
		if len(w) <= 44 || string(w[:4]) != "RIFF" || int(binary.LittleEndian.Uint32(w[40:44])) != len(w)-44 {
			t.Fatalf("%s is not a whole WAV: %d bytes", name, len(w))
		}
		if &w[0] != &wave(name)[0] {
			t.Errorf("%s does not stay in memory", name)
		}
		for _, other := range names[i+1:] {
			if bytes.Equal(w, wave(other)) {
				t.Errorf("%s sounds like %s", name, other)
			}
		}
	}
	if !bytes.Equal(wave(""), wave("soft")) {
		t.Error("an unknown one is not the soft one")
	}
}
