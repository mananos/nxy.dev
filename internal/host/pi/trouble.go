package pi

import (
	"regexp"
	"strconv"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// Pi hands over the error of a provider as text: its own words, after an HTTP
// status when there was one. These patterns are matched against any provider's.
var (
	// a status is only read where one is written, not any number of the text
	status = regexp.MustCompile(`(?i)(?:^|api error \(|\bstatus(?: code)?:? |\bhttp |\bcode:? |"code"\s*:\s*)(\d{3})\b`)

	tooLong = regexp.MustCompile(`(?i)prompt (is )?too long|prompt exceeds max length|request_too_large|request entity too large|` +
		`decoded body exceeds|input is too long|exceeds the context window|maximum context length|maximum prompt length|` +
		`context window exceed|context_window_exceeded|input token count.*exceeds|reduce the length of the messages|` +
		`maximum allowed input length|longer than the model'?s context length|exceeds the limit of \d+|` +
		`available context size|greater than the context length|model token limit|configured context size|` +
		`range of input length|context[_ ]length[_ ]exceeded|too many tokens|token limit exceeded|^4(00|13)\s*(status code)?\s*\(no body\)`)
	// a throttle may talk of tokens too
	throttled = regexp.MustCompile(`(?i)rate.?limit|too many requests|^throttling|^service unavailable`)
	limited   = regexp.MustCompile(`(?i)rate.?limit|too many requests|^throttling|usage.?limit|limit reached|quota|` +
		`resource_exhausted|billing|credit balance|available balance|out of budget|allowance|rate increased too quickly`)
	// what asks for credits, or for what is paid apart from the plan
	noCredits = regexp.MustCompile(`(?i)usage credits|extra usage|insufficient.?credits|(requires?|needs?|purchase|add|buy)( more)? credits`)
	loggedOut = regexp.MustCompile(`(?i)authentication|unauthorized|unauthenticated|permission_error|permission_denied|` +
		`(invalid|incorrect|no|missing) (x-)?api.?key|api.?key (not valid|not found|is invalid|expired)|` +
		`token (has )?expired|not logged in|/login`)
	serverSide = regexp.MustCompile(`(?i)overloaded|server.?error|internal.?error|server_busy|servers are currently busy|` +
		`service.?unavailable|temporarily.?unavailable|api_error|bad gateway|gateway time-?out|provider returned error|` +
		`at capacity|high demand`)
	cutOff = regexp.MustCompile(`(?i)connection|network|fetch failed|socket|websocket|\bterminated\b|timed? ?out|` +
		`ECONN|ETIMEDOUT|EPIPE|ENOTFOUND|EAI_AGAIN|stream (ended|closed)|ended without|premature close|other side closed`)
)

// trouble says what kind of failure an error message of Pi tells of.
func trouble(message string) chat.Trouble {
	code := 0
	if m := status.FindStringSubmatch(message); m != nil {
		code, _ = strconv.Atoi(m[1])
	}
	switch {
	case !throttled.MatchString(message) && (code == 413 || tooLong.MatchString(message)):
		return chat.TroubleTooLong
	case code == 402 || noCredits.MatchString(message):
		return chat.TroubleCredits
	case code == 429 || limited.MatchString(message):
		return chat.TroubleLimit
	case code == 401 || code == 403 || loggedOut.MatchString(message):
		return chat.TroubleLogin
	case code >= 500 && code < 600 || serverSide.MatchString(message):
		return chat.TroubleServer
	case cutOff.MatchString(message):
		return chat.TroubleCut
	}
	return chat.TroubleOther
}
