// Design: docs/architecture/api/process-protocol.md -- who the commands of an ad-hoc session belong to
// Overview: process.go -- Process, which holds the operator for its whole life
// Related: ../server/operator_session.go -- authorizes and accounts the session's commands as this person

package process

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// Operator is the authenticated person who drives a plugin session by hand. The
// session speaks the plugin protocol, but its commands are this person's.
type Operator struct {
	// Caller holds the login name, the remote address and the authorizer bound
	// to the login.
	Caller plugin.CallerIdentity
	// CommitOrigin says how the person reached the router, so that a commit that
	// would cut them off is seen. Nil when the transport stated none.
	CommitOrigin *sourceaccess.CommitOrigin
}

// NewOperatorProcess builds the process of a session that operator drives. The
// operator is set here and never changes, so no request of the session can be
// served before it, or after it, under the identity of a plugin.
func NewOperatorProcess(config plugin.PluginConfig, operator Operator) *Process {
	proc := NewProcess(config)
	proc.operator = &operator
	return proc
}

// Operator answers the person who drives this session, and false for every
// process Ze manages, whose commands are its own, and for a nil process, which
// the bus gate refuses. Safe for concurrent use.
func (p *Process) Operator() (Operator, bool) {
	if p == nil {
		return Operator{}, false
	}
	if p.operator == nil {
		return Operator{}, false
	}
	return *p.operator, true
}
