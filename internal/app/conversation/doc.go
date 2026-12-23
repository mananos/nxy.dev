// Package conversation joins an engine with the saved session of its
// conversation: what the engine reports is saved first and only then shown, so
// what is seen live and what is on disk are the same, with the same numbers.
//
// It knows no engine and no disk: they come in through the interfaces of this
// package.
package conversation
