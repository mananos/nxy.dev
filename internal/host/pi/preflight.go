package pi

import (
	"errors"
	"fmt"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ErrNoProvider is why Preflight fails when Pi has no model to talk to.
var ErrNoProvider = words.NewFault("pi.no_provider")

// fixes says, for each thing that can be missing, the key of what it is and
// what to run.
var fixes = []struct {
	err error
	key string
}{
	{ErrNoNode, "pi.fix.no_node"},
	{ErrOldNode, "pi.fix.old_node"},
	{ErrNoPi, "pi.fix.no_pi"},
	{ErrOldPi, "pi.fix.old_pi"},
	{ErrNoProvider, "pi.fix.no_provider"},
	{ErrNoPermissions, "pi.fix.no_permissions"},
	{ErrNoReply, "pi.fix.no_reply"},
	{ErrNoSession, "pi.fix.no_session"},
}

// explain adds to an error how what is missing is solved. errors.Is still
// tells it apart.
func explain(err error) error {
	for _, f := range fixes {
		if errors.Is(err, f.err) {
			return fmt.Errorf("%w\n%w", err, words.NewFault(f.key))
		}
	}
	return err
}

// notInstalled is explain for a failure of Locate, which stops at the first
// thing missing: without Pi it looks for node too.
func notInstalled(err error) error {
	if errors.Is(err, ErrNoPi) {
		if node := findNode(""); node.Err != nil {
			return errors.Join(explain(err), explain(node.Err))
		}
	}
	return explain(err)
}

// Part is Node or Pi as it was found.
type Part struct {
	Version, Path string // of what is there, even if it is old
	Own           bool   // the copy of nxy
	Err           error  // why it is missing or does not serve; nil if it does
}

// Found is what Pi needs to be launched.
type Found struct{ Node, Pi Part }

// Missing says what is there of Node and Pi and what is missing or old. The
// error says what Pi lacks to be launched and how each is solved; nil when
// nothing does.
func Missing() (Found, error) {
	pi, engines := findPi()
	found := Found{Node: findNode(engines), Pi: pi}
	// a node that was not asked for its version is, to show it
	if n := &found.Node; n.Err == nil && n.Version == "" {
		n.Version, n.Err = runNode(n.Path)
	}
	switch {
	case found.Pi.Err != nil:
		err := explain(found.Pi.Err)
		if errors.Is(err, ErrNoPi) && found.Node.Err != nil {
			err = errors.Join(err, explain(found.Node.Err))
		}
		return found, err
	case found.Node.Err != nil:
		return found, explain(found.Node.Err)
	}
	return found, nil
}

// Preflight says whether there is a provider to talk to, once Pi is open. One
// whose control says that nobody is signed in does not count. The control is
// waited for only when every model is of a provider that has one.
func (s *Session) Preflight() error {
	models, err := s.Models()
	if err == nil && s.signedOut(models) {
		return explain(ErrNoProvider)
	}
	return err
}
