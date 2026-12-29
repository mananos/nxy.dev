package pi

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
)

// priceStatus is the status, reserved by nxy, with what the extension knows of
// the price of the chosen model.
const priceStatus = "nxy:precio"

// priceTold is that: whether it is used with the account of a plan, whether it
// is local or free and, if Pi has no price of it, that of the same model in
// another provider.
type priceTold struct {
	Model string      `json:"model"` // as provider/id
	Plan  bool        `json:"plan,omitempty"`
	Free  bool        `json:"free,omitempty"`
	Price *tokenPrice `json:"price,omitempty"`
}

// tokenPrice is in dollars for a million tokens, as Pi has it.
type tokenPrice struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// priced takes the status of the price of a model.
func (t *translator) priced(text string) {
	var told priceTold
	if json.Unmarshal([]byte(text), &told) == nil {
		t.price = told
	}
}

// spend is what a message says it used, with its price: none with a plan, and an
// estimated one if the provider told none and one is known.
func (t *translator) spend(m *piMessage) *chat.Spend {
	// a summary does not say which model made it: it is taken as the chosen one
	provider, id := m.Provider, m.Model
	if id == "" {
		provider, id, _ = strings.Cut(t.price.Model, "/")
	}
	chosen := provider+"/"+id == t.price.Model
	out := &chat.Spend{}
	if told := spent(m); len(told) > 0 {
		out = told[0].Usage
	}
	switch {
	case providers[provider].plan || t.price.Plan && provider == providerOf(t.price.Model):
		out.Plan, out.Cost = true, nil
	case out.Cost == nil && out.Input != nil:
		answered := cmp.Or(m.Answered, id)
		if strings.HasSuffix(answered, ":free") || chosen && t.price.Free {
			break
		}
		// what the extension told is of the chosen model only
		var told *tokenPrice
		if chosen && answered == id {
			told = t.price.Price
		}
		if cost, ok := estimate(answered, *m.Usage, told); ok {
			out.Cost, out.Estimated = &cost, true
		}
	}
	return out
}

// minorRe is the point of a version, as openrouter writes it.
var minorRe = regexp.MustCompile(`(\d)\.(\d)`)

// estimate is what u costs with the model that answered: by the table of nxy for
// one of Claude, also as openrouter writes it, or else by the price told. False
// if no price is known.
func estimate(model string, u usage, told *tokenPrice) (float64, bool) {
	name := pricing.NormalizeModel(model[strings.LastIndex(model, "/")+1:])
	if strings.HasPrefix(name, "claude-") {
		cost, ok := pricing.CostFor(minorRe.ReplaceAllString(name, "$1-$2"), pricing.Usage{Input: float64(u.Input),
			Output: float64(u.Output), CacheRead: float64(u.CacheRead), CacheWrite5m: float64(u.CacheWrite)}, nil)
		if ok {
			return cost, true
		}
	}
	if told == nil {
		return 0, false
	}
	return (float64(u.Input)*told.Input + float64(u.Output)*told.Output +
		float64(u.CacheRead)*told.CacheRead + float64(u.CacheWrite)*told.CacheWrite) / 1e6, true
}
