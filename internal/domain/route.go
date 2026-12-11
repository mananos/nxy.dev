package domain

// Route is the path a feature takes: small (the main thread edits directly) or large (the full flow).
type Route string

const (
	RouteSmall Route = "small"
	RouteLarge Route = "large"
)

// RiskItem is one risk item (1..6) that fires. Raised is true when nxy raised it from the diff paths
// instead of the model declaring it; Why is the reason, or the file that raised it.
type RiskItem struct {
	N      int    `json:"n"`
	Why    string `json:"why,omitempty"`
	Raised bool   `json:"raised,omitempty"`
}

// RiskDecl is the risk of a feature. Declared is true once the model said "Risk: ..."; Visual is true
// when the only item is 6 and the change is purely visual (it does not escalate, the user looks at it).
type RiskDecl struct {
	Declared bool       `json:"declared,omitempty"`
	Items    []RiskItem `json:"items,omitempty"`
	Visual   bool       `json:"visual,omitempty"`
}

// Fires is true when some risk item fires and the change is not purely visual.
func (r RiskDecl) Fires() bool {
	return len(r.Items) > 0 && !r.Visual
}

// Has is true when item n is among the items.
func (r RiskDecl) Has(n int) bool {
	for _, it := range r.Items {
		if it.N == n {
			return true
		}
	}
	return false
}
