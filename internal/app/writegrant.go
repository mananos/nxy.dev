package app

import (
	"context"
	"strings"
)

// The question the write gate asks, with no feature, when the main thread tries to write code. Its
// answer is the only way the main thread gets to write code until the user's next message.
const (
	WriteGrantQuestion = "nxy: no hay una feature activa; ¿esto es un arreglo chico o abrimos una feature?"
	WriteGrantSmall    = "Arreglo chico"
	WriteGrantFeature  = "Abrir una feature"
)

// writeGrantAsk is the question put to the user.
func writeGrantAsk(names HostNames) *AskSpec {
	return &AskSpec{
		Question: WriteGrantQuestion,
		Header:   "Código",
		Options: []AskOption{
			{Label: WriteGrantSmall, Description: "el hilo principal edita el código, con Edit o consola, hasta tu próximo mensaje; sin tests afectados ni review (después podés pedirlos con " + names.Cmd(reviewCommand) + " run)"},
			{Label: WriteGrantFeature, Description: "lo hace una feature, con plan, lotes, tests y review"},
		},
		After: "and then carry on with their message using the answer",
	}
}

// writeAsk is the question a refusal carries, only when there is a session to keep the answer.
func (h Hooks) writeAsk(ev HookEvent) *AskSpec {
	if h.Sessions == nil || ev.SessionID == "" {
		return nil
	}
	return writeGrantAsk(h.Names)
}

// writeGranted is true while the user's answer lets this session write code.
func (h Hooks) writeGranted(ctx context.Context, ev HookEvent) bool {
	if h.Sessions == nil || ev.SessionID == "" {
		return false
	}
	s, ok, err := h.Sessions.Session(ctx, ev.SessionID)
	return err == nil && ok && s.WriteGrant
}

// answerWriteGrant turns the user's answer into the permission: a small fix grants the session, a
// feature asks for /nxy:feature typed by the user, anything else grants nothing. ok is false when
// the answers are not to that question.
func (h Hooks) answerWriteGrant(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	answer, found := ev.Answers[WriteGrantQuestion]
	if !found {
		return HookResponse{}, false
	}
	switch strings.TrimSpace(answer) {
	case WriteGrantSmall:
		if h.Sessions == nil || ev.SessionID == "" {
			return HookResponse{}, true
		}
		if err := h.Sessions.GrantWrites(ctx, ev.SessionID, sessionFolder(ev), h.now().UnixMilli()); err != nil {
			return HookResponse{}, true
		}
		return HookResponse{Context: "nxy: el usuario dijo que es un arreglo chico: editá el código con Edit o consola las veces que haga falta; vale hasta su próximo mensaje. Si después quiere tests afectados y review de lo que quedó sin commitear, puede escribir " + h.Names.Cmd(reviewCommand) + " run \"qué buscaba\"."}, true
	case WriteGrantFeature:
		return HookResponse{Context: "nxy: el usuario quiere una feature: pedile que escriba `" + h.Names.Cmd(featureCommand) + " <qué quiere>`; no la abras vos ni edites el código."}, true
	}
	return HookResponse{}, true
}
