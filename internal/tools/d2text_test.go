package tools

import (
	"reflect"
	"testing"
	"unicode/utf8"
)

// d2Fixture is the txt of a real d2 0.9.0 render: it puts a space after every accented letter.
var d2Fixture = []string{
	"┌─────────────────┐",
	"│    Má quina     │",
	"│                 │",
	"│    ┌───────┐    │",
	"│    │Señ al │    │",
	"│    │       │    │",
	"│    └───────┘    │  ┌─────────┐",
	"│                 │  │Má quina │",
	"│                 │  │         │",
	"└─────────────────┘  └─────────┘",
	"                           │",
	"                        enví a",
	"                           │",
	"                           ▼",
	"                      ┌───────┐",
	"                      │enví a │",
	"                      │       │",
	"                      └───────┘",
}

func TestCleanD2Text(t *testing.T) {
	want := []string{
		"┌─────────────────┐",
		"│    Máquina      │",
		"│    ┌───────┐    │",
		"│    │Señal  │    │",
		"│    └───────┘    │  ┌─────────┐",
		"│                 │  │Máquina  │",
		"└─────────────────┘  └─────────┘",
		"                           │",
		"                        envía",
		"                           │",
		"                           ▼",
		"                      ┌───────┐",
		"                      │envía  │",
		"                      └───────┘",
	}
	got := CleanD2Text(d2Fixture)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	// the borders stay aligned: the first row and the box rows have the same width
	if utf8.RuneCountInString(got[0]) != utf8.RuneCountInString(got[1]) {
		t.Errorf("borders misaligned: %q vs %q", got[0], got[1])
	}
}

func TestCleanD2TextKeepsParallelEdges(t *testing.T) {
	in := []string{"      │      │", "│     │", "      │"}
	want := []string{"      │      │", "      │"}
	if got := CleanD2Text(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestCleanD2TextKeepsPlainText(t *testing.T) {
	in := []string{"+---+", "| a |", "+---+"}
	if got := CleanD2Text(in); !reflect.DeepEqual(got, in) {
		t.Errorf("plain ascii must not change: %q", got)
	}
}
