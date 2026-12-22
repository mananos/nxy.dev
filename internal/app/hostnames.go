package app

import "strings"

// HostNames are the prefixes the host puts before nxy's names: the texts the user and the model read
// need them, while events and stored features carry the bare names.
type HostNames struct {
	CommandPrefix string
	AgentPrefix   string
}

// Cmd is the slash command of name as the user types it.
func (n HostNames) Cmd(name string) string { return n.CommandPrefix + name }

// Agent is the agent type of role as the host dispatches it.
func (n HostNames) Agent(role string) string { return n.AgentPrefix + role }

// OwnSkill is true when name, as the host records it, is one of nxy's skills.
func (n HostNames) OwnSkill(name string) bool {
	return n.AgentPrefix != "" && strings.HasPrefix(name, n.AgentPrefix)
}

// request is commandRequest for the command name; a host without a command prefix has no commands.
func (n HostNames) request(prompt, name string) (string, bool) {
	if n.CommandPrefix == "" {
		return "", false
	}
	return commandRequest(prompt, n.Cmd(name))
}
