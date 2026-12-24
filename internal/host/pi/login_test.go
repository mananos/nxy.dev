package pi

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestLoginProviders(t *testing.T) {
	account := []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser}
	key := []chat.LoginWay{chat.LoginKey}

	t.Run("who is ready and how to sign in to each", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Providers("")
		if err != nil {
			t.Fatal(err)
		}
		// the bridge takes only an account, whatever Pi says; one with no way in
		// is left out
		want := []chat.Provider{
			{ID: "anthropic", Name: "Anthropic", Ready: true, Ways: append(slices.Clone(account), chat.LoginKey)},
			{ID: "nuevo", Name: "Nuevo", Ways: key},
			{ID: "claude-bridge", Name: "Claude", Ready: true, Ways: account},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("providers = %+v", got)
		}
		c.send("hola") // nothing of the list was shown before the turn
		c.until(ofType(chat.TurnEnded))
		for _, e := range c.events {
			if e.Type == chat.Notice || e.Type == chat.Question || strings.Contains(e.Text, "Anthropic") {
				t.Errorf("event = %+v", e)
			}
		}
	})

	t.Run("refreshing one brings its models without launching again", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Providers("nuevo")
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(got, func(p chat.Provider) bool { return p.ID == "nuevo" }); i < 0 || !got[i].Ready {
			t.Errorf("providers = %+v", got)
		}
		models, err := c.s.Models()
		if err != nil || !slices.ContainsFunc(models, func(m chat.ModelInfo) bool { return m.Provider == "nuevo" }) {
			t.Errorf("models = %+v, %v", models, err)
		}
		if n := len(c.launches()); n != 1 {
			t.Errorf("launches = %d", n)
		}
		var asked []string
		for _, e := range c.received() {
			if e.Type == "prompt" {
				asked = append(asked, e.Message)
			}
		}
		if !reflect.DeepEqual(asked, []string{"/nxy-proveedores nuevo"}) {
			t.Errorf("prompts = %q", asked)
		}
	})

	t.Run("an answer without the list is a clear error", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=sin proveedores"}})
		got, err := c.s.Providers("")
		if err == nil || !strings.Contains(es.Error(err), "qué proveedores hay") {
			t.Errorf("providers = %+v, %v", got, err)
		}
	})

	t.Run("the command of nxy is not offered", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Commands()
		if err != nil || len(got) != 0 {
			t.Errorf("commands = %q, %v", got, err)
		}
	})
}
