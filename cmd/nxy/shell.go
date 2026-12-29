package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/brief"
	"github.com/mananos/nxy.dev/v2/internal/app/conversation"
	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/configedit"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/store/sessions"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
	"github.com/mananos/nxy.dev/v2/internal/tools"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// runShell is the conversation in the terminal. It is not in the usage until the
// shell is complete. The terminal is the one of the process; stdin is only read
// without one.
func runShell(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f, lang, wrong := shellArgs(args)
	dir, _ := os.Getwd() // converse says it if it fails
	said := words.New(shellLang(lang, dir, func() string { return platform.SystemLanguage(os.Getenv) }))
	tell := func(err error) { fmt.Fprintf(stderr, "nxy shell: %s\n", said.Error(err)) }
	if wrong != nil {
		switch wrong.Key {
		case "shell.open.usage":
			fmt.Fprintln(stderr, said.Error(wrong))
		default:
			tell(wrong)
			fmt.Fprintln(stderr, said.Say("shell.open.usage"))
		}
		return 1
	}
	if f.help {
		fmt.Fprintln(stdout, said.Say("shell.open.usage"))
		fmt.Fprintln(stdout, said.Say("shell.open.options"))
		return 0
	}
	var err error
	if f.check {
		out, isFile := stdout.(*os.File)
		err = checkShell(stdin, stdout, said, isFile && terminal.Is(os.Stdin) && terminal.Is(out))
	} else {
		err = converse(stdin, stdout, stderr, f, said)
	}
	if err != nil {
		if !errors.Is(err, errSaid) && !errors.Is(err, errLeft) {
			tell(err)
		}
		return 1
	}
	return 0
}

// shellFlags is what the shell was opened with.
type shellFlags struct {
	model, effort string    // empty leaves the saved ones, or else Pi's
	mode          chat.Mode // of --mode; empty leaves the saved one
	trust         bool      // --trust: ask again if the folder is trusted
	last, resume  bool      // --continue and --resume
	id            string    // of --resume; empty to choose from the list
	help          bool      // -h and --help: say it and do not open
	check         bool      // --check: look at what is needed and do not open
}

// shellArgs reads what the shell was opened with. lang is what --lang asks for,
// read wherever it is, so that what is wrong is said in it. wrong is the first
// thing that keeps the shell from opening.
func shellArgs(args []string) (f shellFlags, lang string, wrong *words.Fault) {
	fail := func(fault *words.Fault) {
		if wrong == nil {
			wrong = fault
		}
	}
	var rest []string
	var mode string
	var moded bool // --mode was written
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			rest = append(rest, arg)
			continue
		}
		option, value, has := strings.Cut(arg, "=")
		var text *string
		var on *bool
		switch strings.TrimPrefix(option[1:], "-") {
		case "lang":
			text = &lang
		case "model":
			text = &f.model
		case "effort":
			text = &f.effort
		case "continue":
			on = &f.last
		case "resume":
			on = &f.resume
		case "trust":
			on = &f.trust
		case "mode":
			text, moded = &mode, true
		case "no-ask": // gone: --mode took its place
			fail(words.NewFault("shell.open.no_ask"))
			continue
		case "check":
			on = &f.check
		case "h", "help":
			f.help = true
			continue
		default:
			fail(words.NewFault("shell.open.unknown", "option", option))
			continue
		}
		switch {
		case on != nil && !has:
			*on = true
		case on != nil:
			b, err := strconv.ParseBool(value)
			if err != nil {
				fail(words.NewFault("shell.open.bad_value", "value", value, "option", option))
			}
			*on = b
		case has:
			*text = value
		case i+1 < len(args):
			i++
			*text = args[i]
		default:
			fail(words.NewFault("shell.open.missing_value", "option", option))
		}
	}
	if moded {
		if m := chat.ParseMode(strings.ToLower(mode)); strings.EqualFold(string(m), mode) {
			f.mode = m
		} else {
			fail(words.NewFault("shell.mode.unknown", "mode", mode))
		}
	}
	// the id of --resume is optional, so it is not a value of the option
	if f.resume && len(rest) > 0 {
		f.id, rest = rest[0], rest[1:]
	}
	if len(rest) > 0 || f.last && f.resume {
		fail(words.NewFault("shell.open.usage"))
	}
	return f, lang, wrong
}

// converse holds conversations until the person leaves; without a terminal, the
// one of a single message.
func converse(stdin io.Reader, stdout, stderr io.Writer, f shellFlags, said *words.Words) error {
	out, isFile := stdout.(*os.File)
	typed := terminal.Is(os.Stdin)
	var plain *plainShell
	switch {
	case typed && isFile && terminal.Is(out):
		if err := terminal.Check(os.Stdin, out); err != nil {
			return err // before launching anything
		}
	case typed: // nobody would know what it waits for
		return words.NewFault("shell.plain.usage")
	default:
		p, done, err := readPlain(stdin, stdout, stderr, f)
		if err != nil {
			return err
		}
		defer done()
		plain = p
	}
	user, err := platform.UserDir()
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	// found once, before anything: what is missing is installed now or not at all
	install, err := readyPi(stdin, stdout, said, plain == nil)
	if err != nil {
		return err
	}
	trust, err := settleTrust(stdout, stderr, said, dir, plain == nil, f.trust, shellColors(os.Getenv, runtime.GOOS))
	if err != nil || trust.left {
		return err
	}
	untrusted := trustNotice(said, trust)
	web := shellWeb(dir)
	failedWeb, err := offerWeb(stdin, stdout, said, plain == nil, web)
	if err != nil {
		return err
	}
	noWeb := cmp.Or(failedWeb, webNotice(said, web))
	// asked with --mode, so it is said on opening, as choosing it with /mode does
	var costs string
	if f.mode == chat.ModeAuto {
		costs = said.Say("shell.mode.auto.cost")
	}
	if plain != nil {
		for _, note := range []string{untrusted, noWeb, costs} {
			if note != "" {
				fmt.Fprintln(stderr, note)
			}
		}
	}
	held := &shellSessions{
		store: sessions.New(filepath.Join(user, "sessions"), said), dir: dir, noWeb: !web, told: pi.NewTold(user), words: said, install: &install,
		memory: shellMemory(dir), trust: trust.flag, unattended: plain != nil,
	}
	root, ok := platform.GitRoot(dir)
	if !ok {
		root = dir
	}
	config := shell.Config{Words: said, Warning: launchWarning(said), Sessions: held, Memory: viewedMemory{held.memory}, Project: filepath.Base(root), Branch: func() string {
		branch, _ := platform.GitBranch(dir)
		return branch
	}}
	if install.Older {
		config.Warning = strings.TrimPrefix(config.Warning+"\n"+olderPi(said, install.Version, install.OwnPi), "\n")
	}
	defaults, ofRepo, err := configFilePaths(dir) // defaults are the one of the user
	if err != nil {
		return err
	}
	// chosen again for every chat, with what is saved by then
	held.opening = func() chat.Mode { return openingMode(f.mode, trust.trusted, defaults) }
	config.Trial = trialVersion()
	config.NoAnimation = !shellAnimation(dir)
	config.Alerts = shellAlerts(dir)
	settings := shellSettings{dir: dir}
	config.Install = installLine(runtime.GOOS)
	if at, ok := installedShell(); ok && plain == nil {
		news := newsAllowed(defaults, ofRepo)
		config.Updates = shellUpdates{dir: at, news: news, words: said}
		settings.shell = at
		if news {
			config.Later = func(ctx context.Context) string { return pluginNotice(ctx, at, user, root, said) }
		}
	}
	config.Settings = settings
	viewer := newShellPictures()
	defer viewer.Close()
	config.Files = shellViewed{shellProject{dir}, viewer}
	config.KeepDefaults = func(model, effort string) error { return keepShellDefaults(defaults, model, effort) }
	config.Modes.Keep = func(m chat.Mode) error { return keepShellMode(defaults, m) }
	config.HasDefaults = func() bool {
		model, _ := shellDefaults(defaults)
		return model != ""
	}
	// a new chat starts with what was asked for, or else with what was saved
	start := func() (lacking, error) {
		model, effort := shellDefaults(defaults)
		return held.start(cmp.Or(f.model, model), cmp.Or(f.effort, effort))
	}
	var lack lacking
	if f.last {
		entries, err := held.List()
		if err != nil {
			return err
		}
		if f.id, ok = shell.Latest(entries); !ok {
			return words.NewFault("shell.open.nothing_saved")
		}
	}
	if f.id != "" {
		config.Resumed = true
		lack, err = held.resume(f.id, f.model, f.effort)
		if errors.Is(err, os.ErrNotExist) {
			err = words.NewFault("shell.open.no_chat", "id", f.id)
		}
	} else if f.resume {
		config.Pick = true
		held.model, held.effort = f.model, f.effort // of the one chosen
		// a new one goes on if none is
		lack, err = start()
	} else {
		lack, err = start()
	}
	if err != nil {
		return err
	}
	if plain != nil {
		return plain.talk(held, lack, config.Resumed, said)
	}
	for _, note := range []string{untrusted, noWeb, costs} {
		if note != "" {
			config.Warning = strings.TrimPrefix(config.Warning+"\n"+note, "\n")
		}
	}
	if note := memoryNotice(said, lack.memory); note != "" {
		config.Warning = strings.TrimPrefix(config.Warning+"\n"+note, "\n")
	}
	config.Chat, config.ID = held.live, held.id
	config.Modes.Start = held.mode
	config.Choose, config.Asked = lack.model != "", lack.model
	config.NoProvider = lack.provider
	// the terminal is restored when it returns
	ran := showShell(out, config)
	id, closed := held.end()
	if id != "" {
		fmt.Fprintln(stdout, said.Say("shell.open.resume_with", "id", id))
	}
	return errors.Join(ran, closed)
}

func showShell(out *os.File, config shell.Config) (err error) {
	term, err := terminal.Open(os.Stdin, out)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.Close()) }()
	// in raw mode Ctrl+C is a key; these come from outside
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	config.Screen = term
	config.Supply = shellSupply(config.Words)
	colors := shellColors(os.Getenv, runtime.GOOS)
	config.NoColor, config.Color256 = colors == canvas.NoColor, colors == canvas.Color256
	// the program of a provider has the terminal to itself while it runs
	config.Login = func(provider string, way chat.LoginWay) (shell.Entered, error) {
		spec, err := pi.LoginProgram(provider, way)
		if err != nil {
			return shell.Entered{}, err
		}
		code, interrupted, err := platform.RunAttached(ctx, spec)
		return shell.Entered{Code: code, Interrupted: interrupted}, err
	}
	return shell.Run(ctx, config)
}

// shellAnimation reports whether shell.animation of the config, of the user or
// of the repo of dir, lets things move on the screen.
func shellAnimation(dir string) bool {
	section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	return section["animation"] != false
}

// shellTrim reports whether shell.trim of the config, of the user or of the repo
// of dir, lets the long outputs reach the model trimmed.
func shellTrim(dir string) bool {
	section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	return section["trim"] != false
}

// shellCondense cuts outputs with rtk, if it is installed and the config of the
// user or of the repo of dir did not turn the filter off. rtk is looked for once,
// at the first output it could cut.
func shellCondense(dir string) func(name, output string) (string, bool) {
	rtk := sync.OnceValue(func() string {
		path, _, _ := tools.FindRtk(os.Getenv)
		return path
	})
	return func(name, output string) (string, bool) {
		settings := platform.LoadFilterSettings(dir, os.Getenv)
		if settings.Off() || rtk() == "" {
			return "", false
		}
		return tools.RtkPipe(rtk(), name, output)
	}
}

// shellSound reports whether shell.sound of the config, of the user or of the
// repo of dir, lets the shell sound.
func shellSound(dir string) bool {
	section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	return section["sound"] != false
}

// shellAlerts is what the config, of the user or of the repo of dir, says of the
// sounds and of the chat almost full. What it does not say, or says wrong, is
// the factory one.
func shellAlerts(dir string) shell.Alerts {
	section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	factory, _ := platform.Defaults()["shell"].(map[string]any)
	// one written by hand that is none of those of the field is the factory one
	value := func(key string) any {
		if field, ok := configedit.Lookup("shell." + key); ok && slices.Contains(field.Options, section[key]) {
			return section[key]
		}
		return factory[key]
	}
	tone := func(key string) string {
		name, _ := value(key).(string)
		return name
	}
	after, _ := value("sound_after").(float64)
	full, _ := value("context_notice").(float64)
	return shell.Alerts{
		Mute: !shellSound(dir), Away: time.Duration(after * float64(time.Second)),
		Done: tone("sound_done"), Failed: tone("sound_failed"), Waiting: tone("sound_waiting"),
		AlmostFull: int(full),
	}
}

// shellWeb reports whether shell.web of the config, of the user or of the repo
// of dir, lets the model search and read the web.
func shellWeb(dir string) bool {
	section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	return section["web"] != false
}

// webNotice is what is told on opening when the search of the web is on, is not
// there and was never offered; empty otherwise.
func webNotice(said *words.Words, on bool) string {
	installed, broken, _ := pi.WebState()
	switch {
	case !on || installed || webAnswers().Offered():
		return ""
	case broken:
		return said.Say("shell.web.broken")
	}
	return said.Say("shell.web.missing")
}

// shellColors is how much color the terminal of system is given, by what the
// environment says of it.
func shellColors(getenv func(string) string, system string) canvas.Level {
	switch truecolor := getenv("COLORTERM"); {
	case getenv("NO_COLOR") != "" || getenv("TERM") == "dumb":
		return canvas.NoColor
	// the console of Windows takes them all and says nothing of it
	case system == "windows" || truecolor == "truecolor" || truecolor == "24bit":
		return canvas.TrueColor
	}
	return canvas.Color256
}

// shellSessions are the saved sessions of the folder, and the one going on.
type shellSessions struct {
	store      *sessions.Store
	dir        string
	opening    func() chat.Mode // the mode a chat is opened with
	mode       chat.Mode        // the one of the last launched
	noWeb      bool             // shell.web is off
	trust      *bool            // what every Pi is told of the folder
	unattended bool             // without a terminal
	told       *pi.Told         // said once while the shell is open
	words      *words.Words
	install    *pi.Install  // the Pi it was opened with
	memory     brief.Memory // of the repo of the folder

	mu            sync.Mutex // held while the one going on changes
	model, effort string     // asked for the next one resumed
	live          *conversation.Live
	id            string
	fresh         bool // started here: not kept if it has no messages
	ended         bool
}

// config is what the session id is started or resumed with.
func (s *shellSessions) config(id, model, effort string, lack *lacking) conversation.Config {
	s.mode = s.opening()
	return conversation.Config{
		Store:  sessionDisk{s.store},
		Header: session.Header{ID: id, Dir: s.dir, Engine: "pi"},
		Launch: launchPi(s.mode, s.noWeb, s.unattended, s.trust, s.install, s.told, s.words, s.memory, lack),
		Model:  model,
		Effort: effort,
		Brief: func() string {
			// without memory it is the instructions of nxy alone
			text, err := s.memory.Text(context.Background())
			lack.memory, lack.read = err, true
			return text
		},
	}
}

// reached sets what is lacking of the memory of a chat that did not read it, as
// one that repeats its saved text.
func (s *shellSessions) reached(lack *lacking) {
	if !lack.read {
		lack.memory = reachMemory(s.memory)
	}
}

// lacking is what a conversation lacks to be talked to.
type lacking struct {
	model    string // the one asked for, if it cannot be used
	provider bool   // there is none ready
	memory   error  // why it is talked to without memory
	read     bool   // the memory was read for it
}

// start goes on with a new conversation, and says what it lacks.
func (s *shellSessions) start(model, effort string) (lack lacking, err error) {
	id := sessionID()
	live, err := conversation.Start(s.config(id, model, effort, &lack))
	if err != nil {
		return lacking{}, err
	}
	s.live, s.id, s.fresh = live, id, true
	return lack, nil
}

// resume goes on with a saved one, like start.
func (s *shellSessions) resume(id, model, effort string) (lack lacking, err error) {
	live, err := conversation.Resume(s.config(id, model, effort, &lack))
	if err != nil {
		return lacking{}, err
	}
	s.live, s.id, s.fresh = live, id, false
	s.reached(&lack)
	return lack, nil
}

func (s *shellSessions) List() ([]session.Entry, error) { return s.store.List(s.dir) }

func (s *shellSessions) Sent(n int) ([]string, error) { return s.store.Sent(s.dir, n) }

// Delete removes a saved session and the file Pi keeps of it, that one first:
// if it cannot, nothing of nxy is removed. warning tells of a file it left.
func (s *shellSessions) Delete(id string) (warning, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.id {
		return nil, words.NewFault("sessions.delete_open")
	}
	err = s.store.DeleteWithEngine(s.dir, id, func(files []string) error {
		for _, file := range files {
			kept, err := pi.RemoveSessionFile(file, s.dir)
			if err != nil {
				return words.NewFault("sessions.engine_left").Because(err)
			}
			if kept {
				warning = words.NewFault("sessions.engine_kept", "file", file)
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, sessions.ErrBusy):
		return nil, words.NewFault("sessions.delete_busy")
	case errors.Is(err, os.ErrNotExist): // deleted elsewhere meanwhile
		return nil, nil
	case err != nil:
		return nil, err
	}
	return warning, nil
}

// Switch resumes a session and then closes the one that was going on.
func (s *shellSessions) Switch(id string) (shell.Opened, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return shell.Opened{}, words.NewFault("shell.open.closed") // nobody waits for it
	}
	left, leftID, fresh := s.live, s.id, s.fresh
	lack, err := s.resume(id, s.model, s.effort)
	if err != nil {
		return shell.Opened{}, err
	}
	s.model, s.effort = "", ""
	_, warning := s.close(left, leftID, fresh)
	return shell.Opened{ID: id, Chat: s.live, Mode: s.mode, Missing: lack.model != "", Asked: lack.model, NoProvider: lack.provider, Warning: warning, Notice: memoryNotice(s.words, lack.memory)}, nil
}

// close ends a conversation and reports whether it is kept: one started here is
// not left for the list without messages.
func (s *shellSessions) close(live *conversation.Live, id string, fresh bool) (kept bool, err error) {
	err = live.Close()
	said, _ := live.Snapshot()
	if err == nil && fresh && !slices.ContainsFunc(said.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		return false, s.store.Delete(s.dir, id)
	}
	return true, err
}

// end closes the one going on, waiting for a switch under way, and returns its id
// if it can be resumed.
func (s *shellSessions) end() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	kept, err := s.close(s.live, s.id, s.fresh)
	if !kept {
		return "", err
	}
	return s.id, err
}

// openingMode is the one a chat is opened with: asked, of --mode, or else the one
// the person saved in the config at defaults, in a folder they trust, or else
// Manual.
func openingMode(asked chat.Mode, trusted bool, defaults string) chat.Mode {
	switch {
	case asked != "":
		return asked
	case !trusted:
		return chat.ModeManual
	}
	return savedMode(defaults)
}

// launchPi starts Pi and sees that it can be talked to: with its permissions and
// with some provider. A model that cannot be used leaves it open, without taking
// messages, and so does the lack of a provider, to sign in to one: both are said
// in lack.
func launchPi(mode chat.Mode, noWeb, unattended bool, trust *bool, install *pi.Install, told *pi.Told, said *words.Words, held brief.Memory, lack *lacking) conversation.Launch {
	return func(o conversation.Options) (conversation.Engine, error) {
		s, err := pi.Open(pi.Options{Dir: o.Dir, Model: o.Model, Effort: o.Effort, Session: o.Session, Mode: mode, NoWeb: noWeb, Unattended: unattended, Searchers: webAnswers(), Searcher: savedSearcher(o.Dir), Trust: trust, Told: told, Words: said, Brief: o.Brief, Said: o.Said, Outputs: o.Outputs, Memory: toolMemory(held, o.Dir), CheckLogin: true, Install: install, Trim: func() bool { return shellTrim(o.Dir) }, Condense: shellCondense(o.Dir), Locator: shellPlaceFinder()})
		if err != nil {
			return nil, err
		}
		err = s.Ready()
		if errors.Is(err, pi.ErrNoModel) {
			lack.model, err = o.Model, nil
		}
		if err == nil {
			if err = s.Preflight(); errors.Is(err, pi.ErrNoProvider) {
				lack.provider, err = true, nil
			}
		}
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		return s, nil
	}
}

// sessionID is new and sorts by when it was made.
func sessionID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // it does not fail
	return fmt.Sprintf("%s-%x", time.Now().UTC().Format("20060102-150405"), b)
}

// sessionDisk is the saved sessions as the conversation asks for them.
type sessionDisk struct{ store *sessions.Store }

func (d sessionDisk) Create(h session.Header) (conversation.Log, error) {
	l, err := d.store.Create(h)
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (d sessionDisk) Open(dir, id string) (conversation.Log, session.Replayed, error) {
	l, r, err := d.store.Open(dir, id)
	if err != nil {
		return nil, r, err
	}
	return l, r, nil
}
