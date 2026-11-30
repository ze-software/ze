// Design: docs/architecture/traffic/cos-dynamic.md -- admitted legacy map users
// Related: shared_access.go -- one original native baseline per map lifetime
//
// The build constraint matches handler.go and session_transaction.go, the
// writers of sessionStore. Without ze_l2tp there are no subscriber sessions,
// no state to keep, and no reachable accessInterface field.

//go:build ze_l2tp

package cos

import (
	"sync"
)

// sessionCoSState is a published profile observation backed by its initialized
// shared owner. Its zero value has no installed policy. Display-only tests may
// construct observations, but native mutations require the exact retained owner.
type sessionCoSState struct {
	accessInterface string
	profileName     string
	// One matching notification consumes the token; the completed transaction
	// itself remains compensatable until the next accepted prepare.
	commandToken string
	owner        *sharedCoSAccess
}

var sessionStore sync.Map

// sessionKey is the canonical subscriber ID of one session, on either
// transport. An L2TP ID embeds the session's packed Birth and a PPPoE ID its
// full access ifindex and session ID, so neither reuses another session's key.
// Callers MUST build it only from an ID subscriber.RequireID admitted.
type sessionKey struct {
	id string
}

// sessionDiagnostic names a session in reports and log lines only. It is
// never an ownership key or native capability. Empty means no session.
type sessionDiagnostic struct {
	subscriberID string
}
