package app

import "context"

// preToolSkill refuses the call to the Skill tool with nxy:feature, nxy:engineer or nxy:change:
// those start only when the user types the command, so Claude has to ask for it. nxy:feature and
// nxy:engineer are refused to the main thread only; nxy:change to subagents too. nxy:gate with
// once or reads off is refused unless the user's last message was /nxy:gate.
func (h Hooks) preToolSkill(ctx context.Context, ev HookEvent) HookResponse {
	switch ev.Skill {
	case "nxy:gate":
		if gateOpening(ev.SkillArgs) {
			if r, denied := h.selfGateDeny(ctx, ev); denied {
				return r
			}
		}
	case "nxy:change":
		return HookResponse{Deny: "Solo arranca tipeado por el usuario, no por un Skill. Decile en una línea que escriba " +
			"/nxy:change <qué cambiar> al principio de su mensaje."}
	case "nxy:feature", "nxy:engineer":
		if ev.AgentID != "" {
			return HookResponse{}
		}
		cmd := "/" + ev.Skill
		return HookResponse{Deny: "Solo arranca tipeado por el usuario, no por un Skill. Decile en una línea que escriba " +
			cmd + " <pedido> al principio de su mensaje (en /nxy:feature <pedido> va lo que quiere hacer)."}
	}
	return HookResponse{}
}
