package words

import (
	"fmt"
	"strings"
)

// Fault is an error the person is going to read: it travels as a key and its
// data, and becomes text when it is shown or saved.
type Fault struct {
	Key   string
	Data  []any // pairs of name and value, as Say takes them
	Cause error // said where the text has {cause}
}

// NewFault is a fault of a key and its data.
func NewFault(key string, data ...any) *Fault { return &Fault{Key: key, Data: data} }

// Because is the same fault with the error that caused it.
func (f *Fault) Because(cause error) *Fault {
	return &Fault{Key: f.Key, Data: f.Data, Cause: cause}
}

// Error is the key and the data, in no language.
func (f *Fault) Error() string {
	var b strings.Builder
	b.WriteString(f.Key)
	for i := 0; i+1 < len(f.Data); i += 2 {
		fmt.Fprintf(&b, " %v=%v", f.Data[i], f.Data[i+1])
	}
	if f.Cause != nil {
		b.WriteString(": " + f.Cause.Error())
	}
	return b.String()
}

// Unwrap gives the cause.
func (f *Fault) Unwrap() error { return f.Cause }

// Is makes errors.Is tell faults apart by their key, whatever their data.
func (f *Fault) Is(target error) bool {
	t, ok := target.(*Fault)
	return ok && t.Key == f.Key
}

// Error is the text of an error: a fault is said, also inside another error or
// joined with others, and what is not a fault stays as it is.
func (w *Words) Error(err error) string {
	switch e := err.(type) {
	case nil:
		return ""
	case *Fault:
		data := e.Data
		if e.Cause != nil {
			data = append(data[:len(data):len(data)], "cause", e.Cause)
		}
		return w.Say(e.Key, data...)
	case interface{ Unwrap() error }:
		return w.within(e.(error), e.Unwrap())
	case interface{ Unwrap() []error }:
		return w.within(e.(error), e.Unwrap()...)
	}
	return err.Error()
}

// within is the text of an error with what it wraps said where it shows.
func (w *Words) within(err error, wrapped ...error) string {
	rest, done := err.Error(), ""
	for _, inner := range wrapped {
		if inner == nil || inner.Error() == "" {
			continue
		}
		before, after, found := strings.Cut(rest, inner.Error())
		if !found {
			continue
		}
		done, rest = done+before+w.Error(inner), after
	}
	return done + rest
}
