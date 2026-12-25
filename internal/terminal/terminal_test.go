package terminal

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/ptytest"
	"github.com/mananos/nxy.dev/v2/internal/screentest"
)

// helperEnv turns the test binary into the program that runs inside the
// simulated terminal.
const helperEnv = "NXY_TERMINAL_HELPER"

func TestMain(m *testing.M) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		os.Exit(m.Run())
	}
	if err := helper(mode); err != nil {
		fmt.Printf("helper failed: %v\r\n", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// lendHelper lends the terminal twice, to a program that reads a line and to one
// that is left with Ctrl+C.
func lendHelper(before state) error {
	enableCtrlC()
	t, err := Open(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	defer t.Close()
	input := t.Input()
	run := func(mode string) func() {
		return func() {
			during, err := save(os.Stdin, os.Stdout)
			fmt.Printf("cooked=%v;\r\n", err == nil && during == before)
			code, interrupted, err := platform.RunAttached(context.Background(), platform.TreeSpec{
				Argv: []string{os.Args[0]},
				Env:  []string{helperEnv + "=" + mode},
			})
			fmt.Printf("failed=%v;code3=%v;interrupted=%v;\r\n", err != nil, code == 3, interrupted)
		}
	}
	// next reports what is typed up to Enter.
	next := func() error {
		var got []byte
		for b := range input {
			got = append(got, b...)
			if strings.ContainsRune(string(got), '\r') {
				fmt.Fprintf(t, "got=%s;\r\n", hex.EncodeToString(got))
				return nil
			}
		}
		return errors.New("input closed early")
	}
	for _, mode := range []string{"lendread", "lendwait"} {
		if err := t.Lend(run(mode)); err != nil {
			return err
		}
		during, err := save(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		fmt.Fprintf(t, "raw=%v;same=%v;\r\n", during != before, t.Input() == input)
		if err := next(); err != nil {
			return err
		}
	}
	return nil
}

// borrower is the program the terminal is lent to, which uses it as it finds it.
func borrower(mode string) error {
	if mode == "lendwait" {
		fmt.Print("waiting;\r\n")
		_, err := bufio.NewReader(os.Stdin).ReadString('\n')
		return err
	}
	var line []byte
	for b := make([]byte, 1); ; {
		if _, err := os.Stdin.Read(b); err != nil {
			return err
		}
		if b[0] == '\n' {
			break
		}
		line = append(line, b[0])
	}
	fmt.Printf("child=[%s];\r\n", strings.TrimRight(string(line), "\r"))
	// what was typed after the line is waiting when the program leaves
	time.Sleep(500 * time.Millisecond)
	os.Exit(3)
	return nil
}

// The modes of the full screen, as the terminal must be asked for them. The keys
// with a modifier are asked for once on the other screen, and given back before
// leaving it: each screen has its own.
const (
	askKeys    = "\x1b[>4;2m\x1b[>1u"
	returnKeys = "\x1b[<u\x1b[>4m"
	screenOn   = "\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?25l" + askKeys
	screenOff  = returnKeys + "\x1b[?25h\x1b[?1006l\x1b[?1002l\x1b[?1049l"
)

// fullHelper keeps what the terminal is asked for, in order: the simulated
// terminal of Windows does not pass every sequence on as it was written.
func fullHelper() error {
	var asked strings.Builder
	check := func(step, want string) error {
		if got := asked.String(); got != want {
			return fmt.Errorf("%s: asked %q, want %q", step, got, want)
		}
		asked.Reset()
		return nil
	}
	open := func() (*Terminal, error) {
		t, err := Open(os.Stdin, os.Stdout)
		if err == nil {
			t.control = &asked
		}
		return t, err
	}
	lent := func() { asked.WriteString("lent") }

	t, err := open()
	if err != nil {
		return err
	}
	if err := t.Lend(lent); err != nil {
		return err
	}
	if err := check("lend before Full", pasteOff+"lent"+pasteOn); err != nil {
		return err
	}
	if err := errors.Join(t.Full(true), t.Full(true)); err != nil {
		return err
	}
	if err := check("on", screenOn); err != nil {
		return err
	}
	var whileLent error
	if err := t.Lend(func() { lent(); whileLent = t.Full(false) }); err != nil {
		return err
	}
	if !errors.Is(whileLent, ErrNotHeld) {
		return fmt.Errorf("Full while lent = %v", whileLent)
	}
	if err := check("lend", screenOff+pasteOff+"lent"+pasteOn+screenOn); err != nil {
		return err
	}
	if err := errors.Join(t.Full(false), t.Full(false)); err != nil {
		return err
	}
	if err := check("off", screenOff); err != nil {
		return err
	}
	if err := t.Lend(lent); err != nil {
		return err
	}
	if err := check("lend after off", pasteOff+"lent"+pasteOn); err != nil {
		return err
	}
	if err := errors.Join(t.Full(true), t.Close(), t.Close()); err != nil {
		return err
	}
	if err := check("close", screenOn+screenOff+pasteOff); err != nil {
		return err
	}
	if err := t.Full(true); !errors.Is(err, ErrNotHeld) {
		return fmt.Errorf("Full after Close = %v", err)
	}

	func() {
		defer func() { _ = recover() }()
		t, err := open()
		if err != nil {
			panic(err)
		}
		defer t.Close()
		if err := t.Full(true); err != nil {
			panic(err)
		}
		panic("boom")
	}()
	if err := check("panic", screenOn+screenOff+pasteOff); err != nil {
		return err
	}

	t, err = open()
	if err != nil {
		return err
	}
	if err := t.Full(true); err != nil {
		return err
	}
	if err := t.Lend(func() { asked.Reset(); _ = t.Close() }); err != nil {
		return err
	}
	// what the other program left is not touched
	if err := check("closed while lent", pasteOff); err != nil {
		return err
	}
	fmt.Print("full=ok;\r\n")
	return nil
}

func helper(mode string) error {
	if mode == "lendread" || mode == "lendwait" {
		return borrower(mode)
	}
	if mode == "full" {
		return fullHelper()
	}
	if mode == "title" {
		return titleHelper()
	}
	before, err := save(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	switch mode {
	case "lend":
		return lendHelper(before)
	case "keys":
		t, err := Open(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		defer t.Close()
		fmt.Fprint(t, "ñandú€ ready;\r\n")
		var got []byte
		for b := range t.Input() {
			got = append(got, b...)
			if strings.ContainsRune(string(got), '\r') {
				fmt.Fprintf(t, "got=%s;\r\n", hex.EncodeToString(got))
				return nil
			}
		}
		return errors.New("input closed early")
	case "size":
		t, err := Open(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		defer t.Close()
		fmt.Fprint(t, "ready;\r\n")
		for b := range t.Input() {
			if strings.ContainsRune(string(b), 'q') {
				return nil
			}
			cols, rows, err := t.Size()
			if err != nil {
				return err
			}
			fmt.Fprintf(t, "size=%dx%d;\r\n", cols, rows)
		}
		return errors.New("input closed early")
	case "panic":
		raw := false
		func() {
			defer func() { _ = recover() }()
			t, err := Open(os.Stdin, os.Stdout)
			if err != nil {
				panic(err)
			}
			defer t.Close()
			during, err := save(os.Stdin, os.Stdout)
			raw = err == nil && during != before
			panic("boom")
		}()
		after, err := save(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		fmt.Printf("raw=%v;restored=%v;\r\n", raw, after == before)
		// The terminal echoes and gives whole lines again.
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			return err
		}
		fmt.Printf("line=[%s];\r\n", strings.TrimRight(line, "\r\n"))
		return nil
	case "once":
		first, err := Open(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		if err := first.Close(); err != nil {
			return err
		}
		if _, ok := <-first.Input(); ok {
			return errors.New("input still open after Close")
		}
		ran := false
		if err := first.Lend(func() { ran = true }); err == nil || ran {
			return fmt.Errorf("Lend after Close = %v, ran %v", err, ran)
		}
		second, err := Open(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		defer second.Close()
		if err := first.Close(); err != nil {
			return err
		}
		during, err := save(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		fmt.Fprintf(second, "stillraw=%v;\r\n", during != before)
		return nil
	case "outpipe":
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		defer r.Close()
		defer w.Close()
		_, openErr := Open(os.Stdin, w)
		after, err := save(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		fmt.Printf("notterminal=%v;untouched=%v;\r\n", errors.Is(openErr, ErrNotTerminal), after == before)
		return nil
	}
	return fmt.Errorf("unknown mode %q", mode)
}

const wait = 20 * time.Second

func start(t *testing.T, mode string) *ptytest.Session {
	t.Helper()
	s, err := ptytest.Start([]string{os.Args[0]}, []string{helperEnv + "=" + mode}, 120, 30)
	if errors.Is(err, ptytest.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func expect(t *testing.T, s *ptytest.Session, text string) {
	t.Helper()
	if err := s.Expect(text, wait); err != nil {
		t.Fatal(err)
	}
}

func send(t *testing.T, s *ptytest.Session, text string) {
	t.Helper()
	if err := s.Send(text); err != nil {
		t.Fatal(err)
	}
}

func exits(t *testing.T, s *ptytest.Session) {
	t.Helper()
	code, err := s.Wait(wait)
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v\n%s", code, err, s.Output())
	}
}

func TestTerminal(t *testing.T) {
	t.Run("keys and accents end to end", func(t *testing.T) {
		s := start(t, "keys")
		expect(t, s, "ñandú€ ready;")
		// Ctrl+C is one more key: it interrupts nothing.
		typed := "hola ñandú €😀\x1b[A\x03\r"
		send(t, s, typed)
		expect(t, s, "got="+hex.EncodeToString([]byte(typed))+";")
		exits(t, s)
	})

	t.Run("size follows the window", func(t *testing.T) {
		s := start(t, "size")
		expect(t, s, "ready;")
		send(t, s, "s")
		expect(t, s, "size=120x30;")
		if err := s.Resize(90, 20); err != nil {
			t.Fatal(err)
		}
		// The new size takes a moment to reach the program.
		var err error
		for i := 0; i < 50; i++ {
			send(t, s, "s")
			if err = s.Expect("size=90x20;", 200*time.Millisecond); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		send(t, s, "q")
		exits(t, s)
	})

	t.Run("restored after a panic", func(t *testing.T) {
		s := start(t, "panic")
		expect(t, s, "raw=true;restored=true;")
		if raw := s.Raw(); !strings.Contains(raw, pasteOn) || !strings.Contains(raw, pasteOff) {
			t.Fatalf("bracketed paste not turned on and off: %q", raw)
		}
		send(t, s, "abc")
		expect(t, s, "abc")
		send(t, s, "\r")
		expect(t, s, "line=[abc];")
		exits(t, s)
	})

	t.Run("close restores only once", func(t *testing.T) {
		s := start(t, "once")
		expect(t, s, "stillraw=true;")
		exits(t, s)
	})

	t.Run("output that is not a terminal", func(t *testing.T) {
		s := start(t, "outpipe")
		expect(t, s, "notterminal=true;untouched=true;")
		exits(t, s)
	})

	t.Run("pipes", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		if term, err := Open(r, w); !errors.Is(err, ErrNotTerminal) || term != nil {
			t.Fatalf("Open with pipes = %v, %v; want ErrNotTerminal", term, err)
		}
		null, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer null.Close()
		for _, f := range []*os.File{r, w, null} {
			if Is(f) {
				t.Errorf("%s is said to be a terminal", f.Name())
			}
		}
	})
}

func TestTerminalFull(t *testing.T) {
	s := start(t, "full")
	expect(t, s, "full=ok;")
	exits(t, s)
}

// What is asked for on lending, closing and after a panic is in TestTerminalFull.
func TestKeysAskedAndReturned(t *testing.T) {
	var asked strings.Builder
	term := &Terminal{control: &asked}
	seen := screentest.New(10, 2)
	for _, step := range []struct {
		on   bool
		want string
	}{{true, screenOn}, {false, screenOff}} {
		asked.Reset()
		if err := term.screen(step.on); err != nil {
			t.Fatal(err)
		}
		if got := asked.String(); got != step.want {
			t.Errorf("screen(%v) asked %q, want %q", step.on, got, step.want)
		}
		seen.WriteString(asked.String())
		if seen.Err() != nil || seen.KeysAsked() != step.on {
			t.Errorf("screen(%v): asked %v, %v", step.on, seen.KeysAsked(), seen.Err())
		}
	}
	// leaving the other screen with them asked leaves them asked for ever
	seen.WriteString(screenOn + "\x1b[?1049l")
	if seen.Err() == nil {
		t.Error("the screen was left without giving the keys back")
	}
}

func TestTerminalLend(t *testing.T) {
	s := start(t, "lend")
	// The program gets the terminal as it was before Open: it echoes.
	expect(t, s, "cooked=true;")
	send(t, s, "typed")
	expect(t, s, "typed")
	send(t, s, "\rLEFTOVER")
	expect(t, s, "child=[typed];")
	expect(t, s, "failed=false;code3=true;interrupted=false;")
	expect(t, s, "raw=true;same=true;")
	if raw := s.Raw(); strings.Count(raw, pasteOn) < 2 || !strings.Contains(raw, pasteOff) {
		t.Fatalf("bracketed paste not turned off and on again: %q", raw)
	}
	send(t, s, "z\r")
	expect(t, s, "got="+hex.EncodeToString([]byte("z\r"))+";")

	// Ctrl+C ends the program and not the one that lent it the terminal.
	expect(t, s, "cooked=true;")
	expect(t, s, "waiting;")
	send(t, s, "\x03")
	expect(t, s, "failed=false;code3=false;interrupted=true;")
	expect(t, s, "raw=true;same=true;")
	send(t, s, "y\r")
	expect(t, s, "got="+hex.EncodeToString([]byte("y\r"))+";")
	exits(t, s)
}
