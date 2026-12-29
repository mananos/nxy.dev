package filter

import (
	"slices"
	"strings"
)

// MakesNoise tells whether a command is known to write mostly what is not asked
// to be read: it runs tests, builds, installs dependencies, lints or formats.
// Each of its parts has to be one of those, or one that writes next to nothing:
// a command that is not known, or a part that reads content, says no.
func MakesNoise(command string) bool {
	some := false
	for _, line := range kindLines.Split(command, -1) {
		for _, segment := range SplitTopLevel(line) {
			segment = strings.TrimPrefix(segment, "& ") // of PowerShell, or |&
			segment = kindStripRtk.ReplaceAllString(segment, "${1}")
			words := programWords(segment)
			if len(words) == 0 || isStateSegment(segment) || quietCommands[words[0]] {
				continue
			}
			if slices.Contains(words, "&") || !noisy(words[0], words[1:]) {
				return false
			}
			some = true
		}
	}
	return some
}

// quietCommands write next to nothing of their own.
var quietCommands = set("echo", "mkdir", "rm", "true", "sleep", "wait", "tee")

// programName is the name of a program without its folder nor its extension.
func programName(word string) string {
	word = strings.Trim(word, `"'`)
	word = strings.ToLower(word[strings.LastIndexAny(word, `/\`)+1:])
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		word = strings.TrimSuffix(word, ext)
	}
	return word
}

// programWords are the words of a segment from its program on, whose name is the
// first one.
func programWords(segment string) []string {
	words := jsFields(segment)
	for len(words) > 0 {
		switch w := words[0]; {
		case isAssignment(w), w == "time", w == "nice", w == "command", w == "exec", w == "env", w == "nohup", w == "sudo":
			words = words[1:]
		case w == "timeout" && len(words) > 2:
			words = words[2:]
		default:
			return append([]string{programName(w)}, words[1:]...)
		}
	}
	return nil
}

// contentFlags ask a tool that makes noise to write what is to be read.
var contentFlags = set(
	"--listTests", "--list-tests", "--list", "--collect-only", "--co", "--showConfig", "--show-config",
	"--show-settings", "--print-config", "--print", "--diff",
)

var (
	// noisyScripts name the scripts and targets that test, build or lint; what
	// follows a colon says which.
	noisyScripts = set("test", "tests", "build", "lint", "format", "fmt", "typecheck", "type-check", "check",
		"compile", "tsc", "e2e", "prettier", "eslint", "spec", "verify", "package", "coverage")
	noisyTargets = set("all", "clean", "install", "dist", "release", "vet")
	// noisyTools make noise whatever they are asked, but for contentFlags.
	noisyTools = set("jest", "vitest", "mocha", "ava", "tap", "eslint", "tsc", "stylelint", "webpack", "rollup", "biome",
		"phpunit", "phpstan", "pest", "pint", "rspec", "rubocop", "pytest", "py.test", "tox", "nox", "mypy", "flake8",
		"pylint", "black", "isort", "pyright", "ninja", "ctest", "shellcheck", "hadolint", "staticcheck", "golangci-lint",
		"javac")
	noisySubcommands = map[string]map[string]bool{
		"cargo":   set("test", "t", "build", "b", "check", "c", "clippy", "fmt", "install", "fetch", "update", "bench", "doc", "nextest"),
		"deno":    set("test", "lint", "fmt", "check", "install", "cache"),
		"dotnet":  set("test", "build", "restore", "publish", "pack", "format", "clean"),
		"pip":     set("install", "download", "wheel"),
		"pip3":    set("install", "download", "wheel"),
		"ruff":    set("check", "format"),
		"git":     set("fetch", "clone"),
		"apt":     set("install", "update", "upgrade"),
		"apt-get": set("install", "update", "upgrade"),
		"brew":    set("install", "update", "upgrade"),
		"winget":  set("install", "upgrade"),
		"mix":     set("test", "compile", "deps.get", "format"),
		"flutter": set("test", "build", "analyze", "pub"),
		"dart":    set("test", "analyze", "compile", "format"),
		"swift":   set("build", "test"),
		"zig":     set("build", "test"),
		"next":    set("build", "lint"),
		"nuxt":    set("build", "lint"),
		"ng":      set("build", "test", "lint"),
		"vite":    set("build"),
		"cypress": set("run", "install"),
	}
	// the flags of each tool whose value is the next word
	valueFlags = map[string]map[string]bool{
		"npm":    set("-C", "--prefix", "-w", "--workspace"),
		"pnpm":   set("-C", "--dir", "--filter", "-F"),
		"yarn":   set("--cwd"),
		"bun":    set("--cwd", "--filter"),
		"go":     set("-C"),
		"make":   set("-C", "-f"),
		"gradle": set("-p", "--project-dir", "-x", "--exclude-task"),
		"maven":  set("-f", "-pl", "-P", "-s", "-T", "--file", "--projects", "--profiles", "--settings", "--threads"),
		"npx":    set("-p", "--package"),
	}
	mavenGoals = set("clean", "compile", "test-compile", "test", "package", "integration-test", "verify", "install",
		"deploy", "surefire:test", "checkstyle:check", "spotless:check", "spotless:apply")
	gradleTasks = []string{"build", "test", "check", "assemble", "compile", "clean", "lint", "spotless", "detekt",
		"ktlint", "integrationtest", "jar", "bootjar", "install", "verify", "package"}
)

// arguments are the words that are no flags nor values of a flag of the tool.
func arguments(tool string, args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case valueFlags[tool][a]:
			i++
		case strings.HasPrefix(a, "-"), strings.HasPrefix(a, "+"), isAssignment(a), strings.ContainsAny(a, "<>"):
		default:
			out = append(out, a)
		}
	}
	return out
}

// after are the words that follow the first one that is word.
func after(args []string, word string) []string {
	return args[slices.Index(args, word)+1:]
}

func noisyScript(name string) bool {
	name, _, _ = strings.Cut(name, ":")
	return noisyScripts[name]
}

// runs is noisy for what a wrapper runs: the words after its own flags.
func runs(tool string, args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case valueFlags[tool][a]:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return noisy(programName(a), args[i+1:])
		}
	}
	return false
}

func noisy(name string, args []string) bool {
	if slices.ContainsFunc(args, func(a string) bool { return contentFlags[a] }) {
		return false
	}
	switch name {
	case "mvn", "mvnw", "mvnd":
		name = "maven"
	case "gradlew":
		name = "gradle"
	case "gmake":
		name = "make"
	}
	found := arguments(name, args)
	sub := ""
	if len(found) > 0 {
		sub = found[0]
	}
	switch name {
	case "npx", "bunx", "pnpx":
		return runs("npx", args)
	case "npm", "pnpm", "yarn", "bun":
		switch sub {
		case "":
			return name == "yarn"
		case "install", "i", "ci", "add", "update", "upgrade", "remove", "uninstall", "rebuild", "dedupe", "test", "t":
			return true
		case "run", "run-script":
			return len(found) > 1 && noisyScript(found[1])
		case "exec", "x", "dlx":
			return runs("npx", after(args, sub))
		}
		if name == "npm" {
			return false
		}
		// a script or a program of the project, by its name
		if name != "bun" && noisyScript(sub) {
			return true
		}
		return noisy(sub, after(args, sub))
	case "node":
		return slices.Contains(args, "--test")
	case "python", "python3", "py":
		for i, a := range args {
			if a == "-m" && i+1 < len(args) {
				switch module := args[i+1]; module {
				case "unittest", "build":
					return true
				case "pytest", "mypy", "flake8", "pylint", "black", "isort", "tox", "ruff", "pip":
					return noisy(module, args[i+2:])
				default:
					return false
				}
			}
			if !strings.HasPrefix(a, "-") {
				return false
			}
		}
		return false
	case "poetry", "uv", "pipenv", "bundle":
		switch sub {
		case "run", "exec":
			return runs(name, after(args, sub))
		case "pip":
			return noisy("pip", after(args, sub))
		case "install", "add", "update", "lock", "sync", "build":
			return true
		}
		return false
	case "go":
		if sub == "mod" {
			return len(found) > 1 && slices.Contains([]string{"download", "tidy", "vendor", "verify"}, found[1])
		}
		return slices.Contains([]string{"test", "build", "vet", "install", "get", "fmt", "clean"}, sub)
	case "make":
		dry := slices.ContainsFunc(args, func(a string) bool {
			return a == "-n" || a == "-p" || a == "--dry-run" || a == "--just-print"
		})
		return !dry && !slices.ContainsFunc(found, func(t string) bool { return !noisyTargets[t] && !noisyScript(t) })
	case "gradle":
		return sub != "" && !slices.ContainsFunc(found, func(task string) bool {
			task = strings.ToLower(task[strings.LastIndex(task, ":")+1:])
			return !slices.ContainsFunc(gradleTasks, func(prefix string) bool { return strings.HasPrefix(task, prefix) })
		})
	case "maven":
		return sub != "" && !slices.ContainsFunc(found, func(goal string) bool { return !mavenGoals[goal] })
	case "composer":
		return slices.Contains([]string{"install", "update", "require", "test"}, sub)
	case "rake":
		return sub == "" || sub == "test" || sub == "spec"
	case "cmake":
		return slices.Contains(args, "--build")
	case "gcc", "g++", "clang", "clang++", "cc", "c++", "rustc":
		return !slices.ContainsFunc(args, func(a string) bool {
			return a == "-E" || a == "-M" || a == "-MM" || a == "-dM" || a == "-S" || strings.HasPrefix(a, "--print")
		})
	case "prettier":
		return slices.ContainsFunc(args, func(a string) bool {
			return slices.Contains([]string{"--check", "-c", "--write", "-w", "-l", "--list-different"}, a)
		})
	case "playwright":
		return sub == "test" || sub == "install"
	case "turbo", "nx":
		return noisyScript(sub) || sub == "affected" || sub == "run" && len(found) > 1 && noisyScript(found[1])
	case "ctest":
		return !slices.Contains(args, "-N")
	case "cargo":
		if slices.Contains(found, "list") {
			return false
		}
	}
	return noisyTools[name] && sub != "list" || noisySubcommands[name][sub]
}
