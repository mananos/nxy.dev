package app

import (
	"context"
	"path"
	"strings"
)

const gateCommand = "gate"

// markPrompt records, for each message the user typed, whether it was /nxy:gate. Hand-backs and
// notifications are not the user: they record nothing.
func (h Hooks) markPrompt(ctx context.Context, ev HookEvent) {
	if h.Sessions == nil || ev.SessionID == "" || ev.PromptFromAgent || ev.AgentID != "" || ev.HandBackAgent != "" {
		return
	}
	_, gate := commandRequest(ev.Prompt, h.Names.Cmd(gateCommand))
	_ = h.Sessions.MarkPrompt(ctx, ev.SessionID, sessionFolder(ev), gate, h.now().UnixMilli())
}

// selfGate stops the model from running `nxy gate once` or `nxy gate reads off` unless the user's
// last message was /nxy:gate. A command without those words never opens the store.
func (h Hooks) selfGate(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	if !ev.HasCommand || !strings.Contains(ev.Command, "gate") || !opensGate(ev.Command) {
		return HookResponse{}, false
	}
	return h.selfGateDeny(ctx, ev)
}

// selfGateDeny is the refusal when the user's last message was not /nxy:gate; unknown counts as no.
func (h Hooks) selfGateDeny(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	if h.Sessions != nil && ev.SessionID != "" {
		if s, ok, err := h.Sessions.Session(ctx, ev.SessionID); err == nil && ok && s.PromptGate {
			return HookResponse{}, false
		}
	}
	gate := h.Names.Cmd(gateCommand)
	return HookResponse{Deny: "nxy: `gate once` y `gate reads off` solo valen si el último mensaje del usuario fue " + gate + ". " +
		"No los corras vos: pedile en una línea que escriba " + gate + " once (o " + gate + " reads off)."}, true
}

// opensGate is true when any segment of the command runs nxy gate once or gate reads off.
func opensGate(cmd string) bool {
	for _, seg := range strings.FieldsFunc(cmd, func(r rune) bool { return r == ';' || r == '|' || r == '&' || r == '\n' || r == '\r' }) {
		toks := strings.Fields(seg)
		for i, t := range toks {
			toks[i] = strings.Trim(t, `"'`+"`")
		}
		for i := 1; i < len(toks); i++ {
			if toks[i] == "gate" && isNxyExe(toks[i-1]) && gateOpening(strings.Join(toks[i+1:], " ")) {
				return true
			}
		}
	}
	return false
}

// gateOpening is true for the args of gate that arm a permission or turn reads off.
func gateOpening(args string) bool {
	var pos []string
	for _, f := range strings.Fields(args) {
		if !strings.HasPrefix(f, "-") {
			pos = append(pos, strings.ToLower(strings.Trim(f, `"'`)))
		}
	}
	if len(pos) == 0 {
		return false
	}
	return pos[0] == "once" || (pos[0] == "reads" && len(pos) > 1 && pos[1] == "off")
}

func isNxyExe(tok string) bool {
	b := strings.ToLower(path.Base(strings.ReplaceAll(tok, `\`, "/")))
	return b == "nxy" || b == "nxy.exe" || b == "nxy.cmd"
}
