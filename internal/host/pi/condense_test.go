package pi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func pasos(from, to int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "paso %d de la construcción\n", i)
	}
	return b.String()
}

func TestCondense(t *testing.T) {
	long := longOutput()
	const test = `{"command":"go test ./..."}`
	// with runs a command with an rtk that answers other, and says what it was
	// asked with.
	with := func(t *testing.T, input, out, other string, failed bool) (chat.Event, []string, []string) {
		t.Helper()
		var asked []string
		c := open(t, Options{Mode: chat.ModeYolo, Condense: func(filter, output string) (string, bool) {
			asked = append(asked, filter+"\n"+output)
			return other, other != ""
		}})
		e, _ := c.ended(step("bash", input, out, failed))
		for _, v := range c.verdicts() {
			if strings.Contains(v, "rtk") || strings.Contains(v, "command") {
				t.Errorf("the command is touched: %s", v)
			}
		}
		return e, c.trimmedGiven(), asked
	}

	t.Run("a shorter one with every error is what is read", func(t *testing.T) {
		e, given, asked := with(t, test, long+"\n\nCommand exited with code 1", "ERROR no compila ZAFIRO\npaso 1 de la construcción\npaso 2 de la construcción\nCORTO", true)
		if len(asked) != 1 || asked[0] != "go-test\n"+long {
			t.Fatalf("asked %d times", len(asked))
		}
		if len(given) != 1 || !strings.HasPrefix(given[0], "ERROR no compila ZAFIRO\npaso 1 de la construcción\npaso 2 de la construcción\nCORTO\n") ||
			!strings.HasSuffix(given[0], "\n\nCommand exited with code 1") || !strings.Contains(given[0], "nxy_output") {
			t.Fatalf("given = %q", given)
		}
		if o := e.Output; o == nil || o.Total != 301 || o.Read != 4 || e.Text != long+"\n\nCommand exited with code 1" {
			t.Errorf("output = %+v", o)
		}
	})

	for name, other := range map[string]string{
		"one that lost an error": "CORTO",
		"one that lost a detail": "ERROR no compila ZAFIRO\nCORTO",
		"one that saves little":  "ERROR no compila ZAFIRO\n" + strings.TrimSuffix(pasos(1, 2)+pasos(282, 300), "\n") + "\nCORTO",
		"one that is longer":     "ERROR no compila ZAFIRO\nCORTO" + strings.Repeat(" más", 2000),
		"none":                   "",
	} {
		t.Run("nxy trims with "+name, func(t *testing.T) {
			_, given, asked := with(t, test, long, other, false)
			if len(asked) != 1 || len(given) != 1 || strings.Contains(given[0], "CORTO") || !strings.Contains(given[0], "paso 300 ") {
				t.Fatalf("asked %d times, given = %q", len(asked), given)
			}
		})
	}

	for name, one := range map[string]struct{ input, out string }{
		"a command without a filter": {build, long},
		"a short output":             {test, "ERROR uno\nlisto"},
		"one asked to be read":       {`{"command":"cat go.log"}`, long},
	} {
		t.Run("is not asked: "+name, func(t *testing.T) {
			if _, _, asked := with(t, one.input, one.out, "CORTO", false); len(asked) != 0 {
				t.Errorf("asked %d times", len(asked))
			}
		})
	}

	t.Run("a failure without an error goes whole", func(t *testing.T) {
		out := strings.ReplaceAll(long, "ERROR no compila", "nada") + "\n\nCommand exited with code 1"
		e, given, _ := with(t, test, out, "CORTO", true)
		if len(given) != 0 || e.Output != nil {
			t.Errorf("given = %q", given)
		}
	})
}
