package chat

import (
	"encoding/json"
	"testing"
	"time"
)

// TestPlanLimits: the last limits reported stay, and come back from what was
// saved with what did not come still unknown.
func TestPlanLimits(t *testing.T) {
	percent, resets := 43, time.Unix(4102444800, 0).UTC()
	said := Event{Type: Limits, Limits: &PlanLimits{Provider: "claude-bridge", Windows: []LimitWindow{
		{Window: WindowFiveHours, Percent: &percent, Resets: &resets},
		{Window: WindowWeek},
	}}}
	line, err := json.Marshal(said)
	if err != nil {
		t.Fatal(err)
	}
	var back Event
	if err := json.Unmarshal(line, &back); err != nil {
		t.Fatal(err)
	}
	var c Chat
	if first := c.Apply(back); first != len(c.Items) || len(c.Items) != 0 {
		t.Errorf("items = %+v", c.Items)
	}
	c.Apply(Event{Type: TurnStarted})
	c.Apply(Event{Type: TurnEnded, Result: Done})
	if c.Limits == nil || c.Limits.Provider != "claude-bridge" || len(c.Limits.Windows) != 2 {
		t.Fatalf("limits = %+v", c.Limits)
	}
	five, week := c.Limits.Windows[0], c.Limits.Windows[1]
	if five.Percent == nil || *five.Percent != 43 || five.Resets == nil || !five.Resets.Equal(resets) {
		t.Errorf("five hours = %+v", five)
	}
	if week.Window != WindowWeek || week.Percent != nil || week.Resets != nil {
		t.Errorf("week = %+v", week)
	}
}
