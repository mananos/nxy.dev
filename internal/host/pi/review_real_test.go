package pi

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiReview checks Auto in the installed Pi, with the reviewer of testdata,
// which calls no model: what it says is told by the file that would be written.
// It refuses what the bridge of Claude would not send apart. It only runs on
// request: NXY_PI_TREE=1.
func TestPiReview(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prueba", "claude-bridge"} {
		t.Run(name, func(t *testing.T) {
			dir, agent := t.TempDir(), t.TempDir()
			log := filepath.Join(t.TempDir(), "revisiones.log")
			s, err := Open(Options{
				Dir: dir, Model: name + "/prueba", Words: es, Mode: chat.ModeAuto,
				Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1", "NXY_TEST_REVIEWS=" + log},
				argv: append(install.Argv(), "--extension", provider),
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
			c := &client{t: t, s: s}

			ends := func(e chat.Event) bool { return e.Type == chat.Question || e.Type == chat.TurnEnded }
			// reviews is what the reviewer was asked and what became of it
			reviews := func() string {
				b, err := os.ReadFile(log)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return string(b)
			}
			missing := func(file string) {
				t.Helper()
				if _, err := os.Stat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s was written: %v", file, err)
				}
			}
			// spent waits for reviewing to have cost that much: what a review
			// that nobody waits for spent comes apart
			spent := func(want float64) {
				t.Helper()
				if name == Bridge {
					want = 0 // a plan covers it: it has no price
				}
				if reviewingCost(c) != want {
					c.waits(func(chat.Event) bool { return reviewingCost(c) >= want })
				}
				if got := reviewingCost(c); got != want {
					t.Errorf("reviewing = %v, want %v; %s", got, want, reviews())
				}
			}
			// runs makes a call that has a yes: nothing is asked
			runs := func(call string) {
				t.Helper()
				asked, marked := c.count(chat.Question), c.reviewed()
				c.send(call)
				if e := c.waits(ends); e.Type != chat.TurnEnded {
					t.Fatalf("%s asked: %+v; %s", call, c.openAsk().Review, reviews())
				}
				if c.count(chat.Question) != asked || c.reviewed() != marked+1 {
					t.Errorf("%s: not marked as reviewed: %+v", call, c.events)
				}
			}
			// asks makes a write that is asked to the person, who says no
			asks := func(file string, want chat.Review) {
				t.Helper()
				marked := c.reviewed()
				c.send(`write {"path":"` + file + `","content":"hecho"}`)
				if e := c.waits(ends); e.Type != chat.Question {
					t.Fatalf("%s did not ask: %s", file, reviews())
				}
				if q := c.openAsk(); !reflect.DeepEqual(q.Review, &want) {
					t.Errorf("%s: review = %+v, want %+v; %s", file, q.Review, want, reviews())
				}
				missing(file) // nothing runs while it is asked
				no := false
				c.answer(c.lastQuestion(), chat.Answer{Confirmed: &no})
				c.waits(ofType(chat.TurnEnded))
				missing(file)
				if c.reviewed() != marked {
					t.Errorf("%s: marked as reviewed: %+v", file, c.events)
				}
			}

			runs(`write {"path":"marca.txt","content":"hecho"}`)
			if b, err := os.ReadFile(filepath.Join(dir, "marca.txt")); err != nil || string(b) != "hecho" {
				t.Errorf("the tool did not run: %q, %v", b, err)
			}
			spent(0.25)
			runs(`bash {"command":"mkdir carpeta"}`)
			if _, err := os.Stat(filepath.Join(dir, "carpeta")); err != nil {
				t.Errorf("the command did not run: %v", err)
			}
			spent(0.5)
			if got := reviews(); !strings.Contains(got, `"person"`) || !strings.Contains(got, "mkdir carpeta") {
				t.Errorf("reviews = %s", got)
			}

			asks("rechazado.txt", chat.Review{Reason: "nadie lo pidió"})
			spent(0.75)
			asks("basura.txt", chat.Review{Failed: true, Reason: es.Say("pi.review.bad_reply")})
			spent(1)
			// it is waited for the 20 seconds
			asks("colgado.txt", chat.Review{Failed: true, Reason: es.Say("pi.review.timeout", "n", 20)})
			spent(1.25)

			// stopped while it is reviewed
			asked, aborted := c.count(chat.Question), strings.Count(reviews(), "abortado")
			c.send(`write {"path":"colgado-frenado.txt","content":"hecho"}`)
			for end := time.After(treeWait); !strings.Contains(reviews(), "colgado-frenado.txt"); {
				select {
				case e, ok := <-c.s.Events():
					c.take(e, ok)
					if ends(e) {
						t.Fatalf("it did not wait for the review: %+v; %s", e, reviews())
					}
				case <-time.After(50 * time.Millisecond):
				case <-end:
					t.Fatalf("not reviewed: %s", reviews())
				}
			}
			c.s.Stop()
			c.waits(ofType(chat.TurnEnded))
			spent(1.5)
			missing("colgado-frenado.txt")
			if c.count(chat.Question) != asked || strings.Count(reviews(), "abortado") != aborted+1 {
				t.Errorf("questions = %d, reviews = %s", c.count(chat.Question), reviews())
			}

			// the chat goes on, and the session of Pi has none of the reviews
			from := len(c.chat.Items)
			c.send("sigo")
			if got := c.replies(from); got != "eco: sigo." {
				t.Errorf("after the stop: %q", got)
			}
			var saved strings.Builder
			if err := filepath.WalkDir(agent, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
					return err
				}
				b, err := os.ReadFile(path)
				saved.Write(b)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if got := saved.String(); !strings.Contains(got, "marca.txt") {
				t.Fatalf("no session saved: %q", got)
			} else {
				for _, of := range []string{"You review one action", `decision`, "person_missing", `\"person\"`, "nadie lo pidió"} {
					if strings.Contains(got, of) {
						t.Errorf("the session of Pi keeps %q of a review", of)
					}
				}
			}
		})
	}
}
