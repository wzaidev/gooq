// Package livetest implements an opt-in, resumed-session live acceptance run.
//
// Parsing and validation never perform network I/O. A Runner does not even call
// its Factory until the explicit live-network environment gate is present. The
// PC factory adds a second, per-connection/per-HTTP-request guard, while message
// mutations have separate environment gates and single-attempt guards.
//
// Reports contain outcomes and counts only. They intentionally have no session,
// credential, URL, message-body, or raw-error fields.
package livetest
