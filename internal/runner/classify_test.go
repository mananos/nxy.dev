package runner

import "testing"

// The texts come from the claude 2.1.353 binary.
func TestClaudeClassify(t *testing.T) {
	cases := []struct {
		text string
		want Kind
	}{
		{"Not logged in · Please run /login", NoLogin},
		{"Session expired. Please run /login to sign in again.", NoLogin},
		{"Claude AI usage limit reached|1700000000", NoQuota},
		{"You've hit your limit · resets 3pm", NoQuota},
		{"You’ve hit your session limit · resets 3pm", NoQuota},
		{"You've hit your usage limit", NoQuota},
		{"You've hit your monthly spend limit", NoQuota},
		{"You're out of usage credits. /model to switch models.", NoQuota},
		{"You’re out of extra usage", NoQuota},
		{"Your org is out of usage", NoQuota},
		{"Credit balance is too low", NoQuota},
		{"5-hour limit reached ∙ resets 3pm", NoQuota},
		{"Fable limit reached", NoQuota},
		{"You've reached your rate limit", NoQuota},
		{"Context limit reached", Other},
		{"boom", Other},
	}
	for _, c := range cases {
		if got := classify(c.text); got != c.want {
			t.Errorf("classify(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}
