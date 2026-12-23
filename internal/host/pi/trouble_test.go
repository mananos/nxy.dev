package pi

import (
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestTrouble(t *testing.T) {
	cases := map[chat.Trouble][]string{
		chat.TroubleLimit: {
			`429 {"type":"error","error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your limit"}}`,
			`OpenAI API error (429): You exceeded your current quota, please check your plan and billing details. insufficient_quota`,
			`Error Code 429: RESOURCE_EXHAUSTED`,
			`Throttling error: Too many tokens, please wait before trying again.`,
			`Your credit balance is too low to access the API.`,
			`You have hit your ChatGPT usage limit (plus plan).`,
			`Monthly usage limit reached`,
		},
		chat.TroubleLogin: {
			`401 {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`,
			`OpenAI API error (401): Incorrect API key provided: sk-abc.`,
			`403 {"type":"error","error":{"type":"permission_error"}}`,
			`API key not valid. Please pass a valid API key.`,
			`No API key found for openai.`,
			`No model selected. Use /login to log into a provider.`,
			`OAuth token has expired. Please obtain a new token.`,
		},
		chat.TroubleServer: {
			`529 overloaded`,
			`500 {"type":"error","error":{"type":"api_error","message":"Internal server error"}}`,
			`OpenAI API error (503): The server is currently unavailable`,
			`502 Bad Gateway`,
			`504 Gateway Timeout`,
			`Provider returned error`,
			`Service unavailable: try again later.`,
		},
		chat.TroubleCut: {
			`Connection error.`,
			`fetch failed`,
			`terminated`,
			`read ECONNRESET`,
			`Request timed out.`,
			`Anthropic stream ended before message_stop`,
			`WebSocket closed 1006`,
		},
		chat.TroubleTooLong: {
			`400 {"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 213462 tokens > 200000 maximum"}}`,
			`OpenAI API error (400): Your input exceeds the context window of this model.`,
			`The input token count (1196265) exceeds the maximum number of tokens allowed`,
			`OpenAI API error (413): Request Entity Too Large`,
			`400 status code (no body)`,
			`This model's maximum context length is 131072 tokens.`,
		},
		chat.TroubleOther: {
			`se rompió`,
			``,
			`404 model: nope not_found_error`,
			`Invalid value for 'max_tokens': must be below 500`,
		},
	}
	for want, messages := range cases {
		for _, m := range messages {
			if got := trouble(m); got != want {
				t.Errorf("trouble(%q) = %q, want %q", m, got, want)
			}
		}
	}
}
