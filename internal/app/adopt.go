package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
)

// `/nxy:review run "<what it was for>"` adopts what is not committed into a small feature: the user
// sees the files, says yes, and only then nxy creates it, with HEAD as its base, and goes to the
// affected tests and the review.
const (
	reviewCommand = "review"

	// AdoptQuestion starts the question of the adoption; the file list follows it.
	AdoptQuestion = "nxy: ¿reviso estos cambios sin commitear como una feature rápida?"
	AdoptYes      = "Sí, revisarlos"
	AdoptNo       = "No"

	// adoptShown is how many files the question lists before it cuts the list.
	adoptShown = 20
)

// adoptPending is what waits in the session for the user's OK: the request and the files shown.
type adoptPending struct {
	Request string   `json:"request"`
	Files   []string `json:"files"`
}

// reviewRunRequest is the text of `/nxy:review run <text>` and whether the prompt is that command.
func (h Hooks) reviewRunRequest(prompt string) (string, bool) {
	rest, ok := commandRequest(prompt, h.Names.Cmd(reviewCommand))
	if !ok {
		return "", false
	}
	rest = strings.TrimLeft(rest, " \t\r\n")
	text, ok := strings.CutPrefix(rest, "run")
	if !ok || (text != "" && !strings.ContainsRune(" \t\r\n", rune(text[0]))) {
		return "", false
	}
	text = strings.TrimSpace(text)
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		text = strings.TrimSpace(text[1 : len(text)-1])
	}
	return text, true
}

// adoptCommand handles `/nxy:review run <what it was for>` typed by the user: it explains and creates
// nothing without text, without a commit or changes, or with a feature active; otherwise it keeps
// the request and the files in the session and asks the user. It reports whether the prompt was it.
func (h Hooks) adoptCommand(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	if ev.PromptFromAgent || ev.AgentID != "" || ev.HandBackAgent != "" {
		return HookResponse{}, false
	}
	text, ok := h.reviewRunRequest(ev.Prompt)
	if !ok {
		return HookResponse{}, false
	}
	if h.Store == nil || h.Repos == nil || h.Sessions == nil || h.Changes == nil || h.Diffs == nil || ev.SessionID == "" {
		return HookResponse{Deny: "nxy: " + h.Names.Cmd(reviewCommand) + " run no puede revisar cambios sueltos en este entorno"}, true
	}
	if text == "" {
		return HookResponse{Deny: "uso: " + h.Names.Cmd(reviewCommand) + ` run "<qué buscabas con estos cambios>"`}, true
	}
	if f, ok := h.featureFor(ctx, ev); ok {
		return HookResponse{Deny: "nxy: la feature " + f.ID + " está en curso (" + string(f.State.Phase.Public()) + "); " + h.Names.Cmd(reviewCommand) +
			" run adopta cambios sueltos y no se mezcla con otra feature. Terminala, o frenala con `nxy feature stop`, y volvé a probar."}, true
	}
	dir := ev.ProjectDir
	if dir == "" {
		dir = ev.Cwd
	}
	if _, isRepo := h.Repos.Root(dir); !isRepo {
		return HookResponse{Deny: "nxy: esta carpeta no es un repo git; " + h.Names.Cmd(reviewCommand) + " run revisa lo no commiteado de un repo."}, true
	}
	head := h.Changes.Head(dir)
	if head == "" {
		return HookResponse{Deny: "nxy: el repo todavía no tiene ningún commit; la review compara contra HEAD, así que no hay contra qué."}, true
	}
	files, err := h.adoptFiles(ctx, dir, head)
	if err != nil {
		return HookResponse{Deny: "nxy: no pude ver los cambios sin commitear: " + err.Error()}, true
	}
	if len(files) == 0 {
		return HookResponse{Deny: "nxy: no hay cambios sin commitear para revisar."}, true
	}
	if err := h.keepAdopt(ctx, ev, adoptPending{Request: text, Files: files}); err != nil {
		return HookResponse{Deny: "nxy: no pude guardar la pregunta: " + err.Error()}, true
	}
	return HookResponse{
		Ask:     adoptAsk(files),
		Context: "nxy: el usuario pidió revisar lo no commiteado; no edites nada ni crees la feature vos: esperá su respuesta.",
	}, true
}

// adoptFiles lists the files that differ from base, deleted and new ones included, sorted.
func (h Hooks) adoptFiles(ctx context.Context, dir, base string) ([]string, error) {
	diffs, err := h.Diffs.Diff(ctx, dir, base)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, d := range diffs {
		if d.Path != "" && !slices.Contains(files, d.Path) {
			files = append(files, d.Path)
		}
	}
	slices.Sort(files)
	return files, nil
}

func (h Hooks) keepAdopt(ctx context.Context, ev HookEvent, p adoptPending) error {
	raw := ""
	if p.Request != "" || len(p.Files) > 0 {
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	return h.Sessions.SetAdopt(ctx, ev.SessionID, sessionFolder(ev), raw, h.now().UnixMilli())
}

// adoptAsk is the question: the files, cut when there are many, and the two ways out.
func adoptAsk(files []string) *AskSpec {
	var b strings.Builder
	b.WriteString(AdoptQuestion)
	for i, f := range files {
		if i == adoptShown {
			b.WriteString("\n… y " + strconv.Itoa(len(files)-adoptShown) + " más")
			break
		}
		b.WriteString("\n- " + f)
	}
	return &AskSpec{
		Question: b.String(),
		Header:   "Review",
		Options: []AskOption{
			{Label: AdoptYes, Description: "nxy crea una feature rápida con base en HEAD, corre los tests afectados y después la review completa"},
			{Label: AdoptNo, Description: "no crea nada"},
		},
		After: "and then carry on with their answer",
	}
}

// adoptAnswerOf finds the user's answer to the adoption question, whose text carries the file list.
func adoptAnswerOf(answers map[string]string) (string, bool) {
	for q, a := range answers {
		if strings.HasPrefix(q, AdoptQuestion) {
			return strings.TrimSpace(a), true
		}
	}
	return "", false
}

// isAdoptQuestion is true for the adoption question, whatever file list it carries.
func isAdoptQuestion(q string) bool { return strings.HasPrefix(q, AdoptQuestion) }

// answerAdopt turns the user's answer to the adoption question into the feature: on the yes it reads
// the files again (asks again if they changed, stops if none are left) and creates the feature; a no,
// or a question nobody is waiting for, creates nothing. ok is false when the answers are not to it.
func (h Hooks) answerAdopt(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	answer, found := adoptAnswerOf(ev.Answers)
	if !found {
		return HookResponse{}, false
	}
	if h.Sessions == nil || h.Store == nil || h.Repos == nil || h.Changes == nil || h.Diffs == nil || ev.SessionID == "" {
		return HookResponse{}, true
	}
	s, ok, err := h.Sessions.Session(ctx, ev.SessionID)
	var pending adoptPending
	if err != nil || !ok || s.Adopt == "" || json.Unmarshal([]byte(s.Adopt), &pending) != nil {
		return HookResponse{Context: "nxy: no había nada pendiente de adoptar (vence con el próximo mensaje del usuario); no se creó nada. Si quiere revisar los cambios sueltos, que escriba " + h.Names.Cmd(reviewCommand) + " run otra vez."}, true
	}
	_ = h.keepAdopt(ctx, ev, adoptPending{})
	if answer != AdoptYes {
		return HookResponse{Context: "nxy: el usuario no quiso revisar los cambios sueltos; no se creó ninguna feature."}, true
	}
	dir := ev.ProjectDir
	if dir == "" {
		dir = ev.Cwd
	}
	head := h.Changes.Head(dir)
	files, err := h.adoptFiles(ctx, dir, head)
	if head == "" || err != nil {
		return HookResponse{Context: "nxy: no pude volver a ver los cambios sin commitear; no se creó ninguna feature."}, true
	}
	if len(files) == 0 {
		return HookResponse{Context: "nxy: ya no quedan cambios sin commitear; no se creó ninguna feature."}, true
	}
	if !slices.Equal(files, pending.Files) {
		pending.Files = files
		if err := h.keepAdopt(ctx, ev, pending); err != nil {
			return HookResponse{Context: "nxy: los archivos cambiaron y no pude guardar la pregunta; no se creó ninguna feature."}, true
		}
		return HookResponse{Ask: adoptAsk(files), Context: "nxy: los archivos sin commitear cambiaron desde que se preguntó; preguntale de nuevo con esta lista."}, true
	}
	return h.createAdopted(ctx, ev, dir, head, pending.Request), true
}

// createAdopted creates the small feature of the adopted changes: base HEAD, risk undeclared, the
// affected tests next, linked to the session. If another feature holds the folder it creates nothing:
// it never opens a worktree.
func (h Hooks) createAdopted(ctx context.Context, ev HookEvent, dir, head, request string) HookResponse {
	s, as, err := flow.Next(domain.State{}, flow.Event{Kind: flow.Adopted, At: h.now().UnixMilli()})
	if err != nil {
		return HookResponse{Context: "nxy: no pude crear la feature; no se creó nada."}
	}
	home := h.Repos.Checkout(dir)
	f := domain.Feature{
		Repo: h.Repos.Key(dir), ProjectDir: dir, Home: home, Holds: []string{home}, Request: request,
		State: s, Next: mainThreadAction(as), Route: domain.RouteSmall,
		RouteWhy: "cambios sin commitear adoptados con " + h.Names.Cmd(reviewCommand) + " run", Plan: minimalPlan(request), Base: head,
	}
	id, err := h.Store.CreateFeature(ctx, f)
	if errors.Is(err, ErrActiveFeature) {
		return HookResponse{Context: "nxy: otra feature tomó esta carpeta mientras tanto; no se creó nada (nxy no abre un worktree para esto). Que el usuario termine esa feature y escriba " + h.Names.Cmd(reviewCommand) + " run otra vez."}
	}
	if err != nil {
		return HookResponse{Context: "nxy: no pude crear la feature (" + err.Error() + "); no se creó nada."}
	}
	f.ID = id
	_ = h.Sessions.LinkFeature(ctx, ev.SessionID, id)
	return HookResponse{Next: &Next{Feature: f}}
}
