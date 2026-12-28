package filter

import (
	"slices"
	"strings"
)

// The programs that change a server or production, and the ones that delete
// there. A program that is not here is taken as one that does neither.

// service is what a program does to a server. changes and deletes are the
// starts of its subcommands; valued are its options that take the next word.
type service struct {
	changes, deletes, valued []string
}

var services = func() map[string]service {
	terraform := service{
		changes: []string{"apply", "import", "taint", "untaint", "force-unlock", "state mv", "state rm", "state push",
			"state replace-provider", "workspace delete"},
		deletes: []string{"destroy"},
	}
	kubectl := service{
		changes: []string{"apply", "create", "replace", "patch", "edit", "scale", "autoscale", "set", "rollout restart",
			"rollout undo", "rollout pause", "rollout resume", "annotate", "label", "taint", "cordon", "uncordon", "drain",
			"expose", "run", "cp", "exec"},
		deletes: []string{"delete"},
		valued: []string{"-n", "--namespace", "--context", "--kubeconfig", "--cluster", "--user", "-s", "--server", "--as",
			"--token", "-v", "--request-timeout", "-f", "--filename", "-c", "--container"},
	}
	docker := service{
		changes: []string{"push", "image push", "compose push", "manifest push", "stack deploy", "service create",
			"service update", "service scale", "service rollback"},
		deletes: []string{"stack rm", "service rm"},
		valued:  []string{"--context", "-H", "--host", "--config", "-l", "--log-level", "-f", "--file", "-p", "--project-name", "--profile"},
	}
	serverless := service{
		changes: []string{"deploy", "rollback"},
		deletes: []string{"remove"},
		valued:  []string{"--stage", "-s", "--region", "-r", "--config", "-c", "--aws-profile"},
	}
	fly := service{
		changes: []string{"deploy", "launch", "scale", "secrets set", "secrets unset"},
		deletes: []string{"destroy", "apps destroy"},
		valued:  []string{"-a", "--app", "-c", "--config"},
	}
	return map[string]service{
		"terraform":  terraform,
		"tofu":       terraform,
		"terragrunt": terraform,
		"pulumi": {
			changes: []string{"up", "update", "import", "refresh"},
			deletes: []string{"destroy", "stack rm"},
			valued:  []string{"-C", "--cwd", "-s", "--stack", "--color"},
		},
		"kubectl": kubectl,
		"oc":      kubectl,
		"helm": {
			changes: []string{"install", "upgrade", "rollback", "push"},
			deletes: []string{"uninstall", "delete", "del", "un"},
			valued:  []string{"-n", "--namespace", "--kube-context", "--kubeconfig"},
		},
		"docker":         docker,
		"podman":         docker,
		"docker-compose": {changes: []string{"push"}, valued: docker.valued},
		"cdk": {
			changes: []string{"deploy", "import", "bootstrap", "watch"},
			deletes: []string{"destroy"},
			valued:  []string{"-a", "--app", "--profile", "-c", "--context"},
		},
		"serverless": serverless,
		"sls":        serverless,
		"sam":        {changes: []string{"deploy"}, deletes: []string{"delete"}, valued: []string{"--profile", "--region"}},
		// without a subcommand it deploys: see serves
		"vercel": {deletes: []string{"remove", "rm"}, valued: []string{"--cwd", "--token", "-t", "--scope", "-S"}},
		"netlify": {
			changes: []string{"deploy"},
			deletes: []string{"sites:delete"},
			valued:  []string{"--auth", "--site"},
		},
		"fly":    fly,
		"flyctl": fly,
		"wrangler": {
			changes: []string{"deploy", "publish", "rollback", "pages deploy", "pages publish", "secret put"},
			deletes: []string{"delete", "secret delete"},
			valued:  []string{"-c", "--config", "-e", "--env"},
		},
		"firebase": {
			changes: []string{"deploy", "hosting:channel:deploy"},
			deletes: []string{"firestore:delete", "database:remove", "functions:delete", "hosting:channel:delete"},
			valued:  []string{"-P", "--project", "--token"},
		},
		// their subcommands are of any depth: see serves
		"gcloud": {valued: []string{"--project", "--account", "--configuration", "--region", "--zone"}},
		"az":     {valued: []string{"--subscription", "-o", "--output"}},
		"aws": {valued: []string{"--profile", "--region", "--endpoint-url", "--output", "--query", "--exclude", "--include",
			"--acl", "--cache-control", "--content-type", "--storage-class", "--metadata", "--sse"}},
		"gh":               {changes: []string{"release create", "release upload", "release edit", "workflow run"}, valued: []string{"-R", "--repo", "--hostname"}},
		"railway":          {changes: []string{"up", "redeploy"}, deletes: []string{"down"}},
		"supabase":         {changes: []string{"db push", "functions deploy"}, deletes: []string{"functions delete", "projects delete"}},
		"eb":               {changes: []string{"deploy"}, deletes: []string{"terminate"}, valued: []string{"--profile", "--region"}},
		"kamal":            {changes: []string{"deploy", "redeploy", "rollback", "setup"}, deletes: []string{"remove"}},
		"ansible-playbook": {},
	}
}()

// behind takes off what runs a program of the project: npx, bunx, pnpm exec and
// the like.
func behind(name string, args []harmWord) (string, []harmWord) {
	var rest []harmWord
	switch name {
	case "npx", "bunx":
		rest = leading(args, "-p", "--package", "-c", "--call")
	case "npm":
		rest = leading(args, "--prefix")
		if len(rest) == 0 || rest[0].text != "exec" && rest[0].text != "x" {
			return name, args
		}
		rest = leading(rest[1:], "-p", "--package", "-c", "--call")
	case "pnpm", "yarn":
		rest = leading(args, "--prefix", "--filter", "-F", "-C", "--dir", "--cwd")
		if len(rest) > 0 && (rest[0].text == "exec" || rest[0].text == "dlx") {
			rest = leading(rest[1:])
		}
	}
	if len(rest) == 0 {
		return name, args
	}
	program := commandName(rest[0].text)
	if i := strings.LastIndexByte(program, '@'); i > 0 {
		program = program[:i]
	}
	return program, rest[1:]
}

// subcommands are the words of args that are not options nor their values.
func subcommands(args []harmWord, valued []string) []harmWord {
	var out []harmWord
	for i := 0; i < len(args); i++ {
		switch t := args[i].text; {
		case t == "--":
			return out
		case len(t) > 1 && t[0] == '-':
			if slices.Contains(valued, t) {
				i++
			}
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// onlyTells reports whether the options say that nothing is changed.
func onlyTells(args []harmWord) bool {
	for i, a := range args {
		switch t := a.text; t {
		case "--":
			return false
		case "--version":
			// followed by a value it is the version of what is deployed
			if i+1 == len(args) || strings.HasPrefix(args[i+1].text, "-") {
				return true
			}
		case "--dry-run", "--dryrun", "--check", "--help", "-help", "--syntax-check", "--list-hosts", "--list-tasks":
			return true
		default:
			if value, ok := strings.CutPrefix(t, "--dry-run="); ok && value != "none" && value != "false" {
				return true
			}
		}
	}
	return false
}

// dataWord reports whether the word is what only running it tells.
func dataWord(w harmWord) bool { return fromData(w) || w.open && w.text == "{}" }

// starts reports whether the subcommands start as one of the patterns, and
// whether one that comes from a variable may make them.
func starts(ops []harmWord, patterns []string) (found, data bool) {
	for _, pattern := range patterns {
		for i, part := range strings.Fields(pattern) {
			if i >= len(ops) {
				break
			}
			if dataWord(ops[i]) {
				data = true
			}
			if ops[i].text != part {
				break
			}
			found = found || i == strings.Count(pattern, " ")
		}
	}
	return found, data
}

// serves notes a command that changes a server, and reports whether it deletes
// there.
func (h *harmer) serves(name string, args []harmWord) (deletes bool) {
	name, args = behind(name, args)
	if name == "rsync" || name == "scp" {
		ops := operands(args)
		if len(ops) > 1 && remote(ops[len(ops)-1].text) && !has(args, "--dry-run") && (name == "scp" || !short(args, 'n')) {
			h.risk.Server = true
		}
		return false
	}
	s, known := services[name]
	if !known || onlyTells(args) {
		return false
	}
	ops := subcommands(args, s.valued)
	if name == "terragrunt" && len(ops) > 0 && (ops[0].text == "run-all" || ops[0].text == "run") {
		ops = ops[1:]
	}
	if name == "kubectl" || name == "oc" {
		// the value of an option that is not listed is not the verb
		reads := []string{"get", "describe", "logs", "diff", "config", "version", "top", "explain", "auth", "port-forward", "wait"}
		if i := slices.IndexFunc(ops, func(w harmWord) bool {
			return dataWord(w) || slices.Contains(s.changes, w.text) || slices.Contains(s.deletes, w.text) ||
				slices.Contains(reads, w.text) || w.text == "rollout"
		}); i >= 0 {
			ops = ops[i:]
		}
	}
	deletes, _ = starts(ops, s.deletes)
	changes, data := starts(ops, s.changes)
	changes = changes || data

	switch name {
	case "gh":
		if len(ops) > 0 && ops[0].text == "api" {
			changes, deletes = ghAPI(args)
		}
	case "terraform", "tofu", "terragrunt":
		deletes = deletes || len(ops) > 0 && ops[0].text == "apply" && has(args, "-destroy", "--destroy")
	case "docker", "podman", "docker-compose":
		changes = changes || has(args, "--push") && slices.ContainsFunc(ops, func(w harmWord) bool {
			return w.text == "build" || w.text == "bake"
		})
	case "kubectl", "oc":
		// what runs in the pod may only read
		if i := slices.IndexFunc(args, func(w harmWord) bool { return w.text == "--" }); i >= 0 && len(ops) > 0 && ops[0].text == "exec" {
			changes = !readsOnly(joined(args[i+1:]))
		}
	case "vercel":
		reads := []string{"dev", "build", "ls", "list", "logs", "inspect", "login", "logout", "link", "pull", "whoami", "help", "init", "switch", "teams"}
		read, _ := starts(ops, append(reads, "env ls", "env pull", "domains ls", "projects ls"))
		changes = !read
	case "gcloud", "az":
		writes := func(w harmWord) bool { return slices.Contains([]string{"deploy", "create", "update", "up"}, w.text) }
		deletes = slices.ContainsFunc(ops, func(w harmWord) bool { return w.text == "delete" })
		changes = slices.ContainsFunc(ops, writes) || slices.ContainsFunc(ops[:min(2, len(ops))], dataWord)
	case "aws":
		changes, deletes = awsDoes(ops, args)
	case "ansible-playbook":
		changes = !has(args, "-C")
	}
	h.risk.Server = h.risk.Server || changes || deletes
	return deletes
}

// ghAPI reads a call of `gh api`: its method, or the fields that make it one
// that writes.
func ghAPI(args []harmWord) (changes, deletes bool) {
	var method harmWord
	fields := false
	for i, a := range args {
		name, value, inline := strings.Cut(a.text, "=")
		switch {
		case a.text == "-X" || a.text == "--method":
			if i+1 < len(args) {
				method = args[i+1]
			}
		case name == "--method" && inline:
			method = harmWord{value, a.open}
		case strings.HasPrefix(a.text, "-X"):
			method = harmWord{strings.TrimPrefix(a.text[2:], "="), a.open}
		case strings.HasPrefix(a.text, "-f") || strings.HasPrefix(a.text, "-F") || name == "--field" || name == "--raw-field" || name == "--input":
			fields = true
		}
	}
	switch strings.ToUpper(method.text) {
	case "DELETE":
		return true, true
	case "POST", "PUT", "PATCH":
		return true, false
	case "":
		return fields, false
	}
	return dataWord(method), false
}

// awsDoes reads a command of aws: the service and the operation.
func awsDoes(ops, args []harmWord) (changes, deletes bool) {
	if len(ops) < 2 {
		return len(ops) == 1 && dataWord(ops[0]), false
	}
	op := ops[1].text
	if dataWord(ops[0]) || dataWord(ops[1]) {
		return true, false
	}
	if ops[0].text == "s3" {
		up := len(ops) > 2 && strings.HasPrefix(ops[len(ops)-1].text, "s3://")
		switch op {
		case "rm", "rb":
			return true, true
		case "mb":
			return true, false
		case "cp":
			return up, false
		case "mv": // from a bucket, it takes the source out of it
			return slices.ContainsFunc(ops[2:], func(w harmWord) bool { return strings.HasPrefix(w.text, "s3://") }), false
		case "sync":
			return up, up && has(args, "--delete")
		}
		return false, false
	}
	starts := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(op, p) })
	}
	deletes = starts("delete", "terminate")
	return deletes || op == "deploy" || starts("create-", "update-", "put-", "run-", "start-", "stop-", "reboot-", "modify-"), deletes
}

// readers are the programs that, in another machine, only read.
var readers = []string{"ls", "cat", "tail", "head", "df", "du", "ps", "grep", "egrep", "zcat", "less", "uptime", "whoami", "id",
	"hostname", "uname", "free", "date", "pwd", "wc", "stat", "file", "which", "echo", "printf", "printenv", "netstat", "ss",
	"lsof", "find", "journalctl", "sort", "uniq", "cut", "cd", "true", "test", "[", "[["}

// readerSubs are the subcommands that only read of those that also change.
var readerSubs = map[string][]string{
	"systemctl": {"status", "is-active", "is-enabled", "is-failed", "list-units", "list-timers", "show", "cat"},
	"docker":    {"ps", "logs", "images", "inspect", "stats", "version", "info"},
	"kubectl":   {"get", "describe", "logs", "top", "version"},
	"terraform": {"plan", "show", "output", "version"},
	"git":       {"status", "log", "diff", "show"},
}

// readsOnly reports whether all that the text runs only reads.
func readsOnly(text string) bool {
	l := &harmLexer{src: text, sh: inBash}
	l.run(false)
	return !l.unclosed && allRead(l.out, 0)
}

func allRead(list []*harmCommand, depth int) bool {
	return depth <= maxNested && !slices.ContainsFunc(list, func(c *harmCommand) bool {
		for _, sub := range c.subs {
			if !allRead(sub, depth+1) {
				return true
			}
		}
		for _, r := range c.redirects {
			switch t := r.target.text; {
			case strings.HasPrefix(r.op, "<") && r.op != "<>":
			case t == "/dev/null" || r.op == ">&" && (t == "-" || allDigits.MatchString(t)):
			default:
				return true
			}
		}
		words := unwrap(c.words)
		return len(words) > 0 && !reads(commandName(words[0].text), words[1:])
	})
}

// reads reports whether the program, with those words, only reads.
func reads(name string, args []harmWord) bool {
	if subs, ok := readerSubs[name]; ok {
		ops := subcommands(args, services[name].valued)
		return len(ops) > 0 && slices.Contains(subs, ops[0].text)
	}
	if !slices.Contains(readers, name) {
		return false
	}
	writes := func(prefixes ...string) bool {
		return slices.ContainsFunc(args, func(w harmWord) bool {
			return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(w.text, p) })
		})
	}
	switch name {
	case "find":
		return !writes("-delete", "-exec", "-ok", "-fprint", "-fls")
	case "journalctl":
		return !writes("--vacuum", "--rotate", "--flush")
	case "sort":
		return !writes("-o", "--output")
	case "date":
		return !writes("-s", "--set")
	case "hostname":
		return len(operands(args)) == 0
	}
	return true
}
