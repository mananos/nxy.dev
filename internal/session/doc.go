// Package session is the format and the rules of a nxy session: a conversation
// that nxy itself saves, one file per session, as a header line followed by
// numbered records that are only ever appended. It does no I/O: an adapter
// reads and writes the files.
//
// It is not sessionlog, which reads the transcripts a host writes about its own
// conversations: those are the host's, and these do not depend on them.
package session
