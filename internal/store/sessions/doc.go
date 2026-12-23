// Package sessions is the disk adapter of internal/session: one file per
// session, grouped by the folder of the conversation, and a lock file next to
// each so only one writer appends to it. The system releases the lock of a
// process that dies.
package sessions
