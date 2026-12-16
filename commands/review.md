---
description: Review — mirá qué review le toca a la feature (assess), la última review, las stats de los lentes o reportá un problema que se le escapó
argument-hint: [run "<what it was for>" | assess [--json] | show | status | escape "<text>" --question "<q>" [--lens base]]
allowed-tools: Bash(sh "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd" review:*)
---

Request: $ARGUMENTS

`assess` (read-only) shows the review decision of the feature: the tier (quick or full) follows the risk items of the change, not its size, and it fails closed: when in doubt the review is full. These force a full review: risk not declared by the implementer (`risk_undeclared`), a changed file that could not be read, no diff, a binary or empty file, and any `.md` in an operational path (agents, commands, prompts, lenses, hooks, internal, cmd...) as `active_doc`. A medium or high risk in the planner's batch also makes it full (`plan_risk`).

`run "<what it was for>"` adopts what is not committed into a quick feature (base HEAD) and goes to the affected tests and the review. For `run` do not use Bash: nxy's hook already asked the user (the files and a yes or no) or explained why it did nothing; follow what it said, and do not create the feature yourself.

For the other subcommands, run `sh "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd" review <subcommand and arguments>` with the Bash tool, and show its output to the user verbatim. Put every free text (the escape) between single quotes, writing a `'` inside it as `'\''`; the text may have parentheses and double quotes. `escape` always needs the question the rule settles (`--question`): without it the command fails, so ask the user for it instead of inventing one. Never report an escape on your own: only when the user asked for it with this command. With an active feature the escape is only a candidate for the closing question; without one it is saved as a repo rule right away.
