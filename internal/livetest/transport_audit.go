package livetest

import "github.com/wzaidev/gooq/protocol/system"

// TransportAuditSnapshot is a read-only, sanitized L4 integration surface. It
// is not included in Report and is not online delivery/acceptance evidence.
type TransportAuditSnapshot struct {
	ConnectionGeneration uint64                      `json:"connection_generation"`
	Requests             []system.RequestDisposition `json:"requests"`
}

// TransportAuditor is implemented by PCAdapter without expanding the legacy
// Client interface or changing Runner's response classification.
type TransportAuditor interface {
	TransportAudit() TransportAuditSnapshot
}

var _ TransportAuditor = (*PCAdapter)(nil)

// TransportAudit returns a fresh snapshot slice. Generation zero means no
// admitted connection; request records contain no command, body or secret text.
func (a *PCAdapter) TransportAudit() TransportAuditSnapshot {
	snapshot := TransportAuditSnapshot{Requests: make([]system.RequestDisposition, 0)}
	if a == nil {
		return snapshot
	}
	if a.hooks.connectionGeneration != nil {
		snapshot.ConnectionGeneration = a.hooks.connectionGeneration()
	}
	if a.hooks.dispositions != nil {
		records := a.hooks.dispositions()
		snapshot.Requests = append(snapshot.Requests, records...)
	}
	return snapshot
}
