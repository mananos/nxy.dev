package claudecode

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/app"
)

// Claude Code puts the plugin name before its commands and agents.
const (
	commandPrefix = "/nxy:"
	agentPrefix   = "nxy:"
)

// askTool is Claude Code's tool to ask the user.
const askTool = "AskUserQuestion"

// Claude Code's names of the events and tools the app knows by a neutral one; the rest pass as they are.
var (
	neutralEvents = map[string]string{"Stop": app.EventTurnEnd, "SubagentStop": app.EventAgentStop}
	neutralTools  = map[string]string{askTool: app.ToolAskUser}
)

// neutralName is the app's name of a Claude Code event or tool.
func neutralName(table map[string]string, host string) string {
	if n, ok := table[host]; ok {
		return n
	}
	return host
}

// hostName is the way back of neutralName.
func hostName(table map[string]string, neutral string) string {
	for host, n := range table {
		if n == neutral {
			return host
		}
	}
	return neutral
}

// Names are the prefixes of nxy's commands and agents in Claude Code.
func Names() app.HostNames {
	return app.HostNames{CommandPrefix: commandPrefix, AgentPrefix: agentPrefix}
}

// RoleOf is the bare name of an nxy agent or skill; empty when it is not nxy's.
func RoleOf(agentType string) string {
	role, ok := strings.CutPrefix(agentType, agentPrefix)
	if !ok {
		return ""
	}
	return role
}
