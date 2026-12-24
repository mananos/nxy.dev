package pi

import (
	"encoding/json"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	providersCommand = "nxy-proveedores" // the extension registers it
	// providersStatus is the reserved key of the status the command answers with.
	providersStatus = "nxy:proveedores"
)

// Providers lists the providers that can be signed in to. With the id of one in
// refresh, the running Pi reads it again first, and Models then has what it
// offers.
func (s *Session) Providers(refresh string) ([]chat.Provider, error) {
	message := "/" + providersCommand
	if refresh != "" {
		message += " " + refresh
	}
	r, err := s.call(command{Type: "prompt", Message: message})
	if err != nil {
		return nil, err
	}
	var told []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Ready   bool   `json:"ready"`
		Account bool   `json:"account"`
		Key     bool   `json:"key"`
	}
	if json.Unmarshal([]byte(r.providers), &told) != nil {
		return nil, words.NewFault("pi.no_providers")
	}
	var out []chat.Provider
	for _, p := range told {
		if ways := loginWays(p.ID, p.Account, p.Key); len(ways) > 0 {
			out = append(out, chat.Provider{ID: p.ID, Name: p.Name, Ready: p.Ready, Ways: ways})
		}
	}
	return out, nil
}
