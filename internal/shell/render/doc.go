// Package render draws the snapshot of a conversation as the rows of a terminal,
// without taking the whole screen: what is finished goes to the history of the
// terminal, and only what is still changing is drawn again.
//
// It is pure: it does not open a terminal, ask its size, read the environment or
// write. The caller hands a View to the Painter and writes what it returns.
package render
