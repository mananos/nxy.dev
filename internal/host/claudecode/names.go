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
