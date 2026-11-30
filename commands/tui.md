---
description: Abre la TUI de nxy en un panel al lado, o muestra el comando para otra terminal
allowed-tools: Bash(sh "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd" tui split:*)
---

```
!`sh "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd" tui split`
```

Show the block above to the user verbatim. It opened the TUI in a pane beside this one when the terminal can split (Windows Terminal, tmux, WezTerm); otherwise it shows the command to paste in another terminal. Do not open terminals yourself and do not run the TUI.
