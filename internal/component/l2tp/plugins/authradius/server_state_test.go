// Design: docs/architecture/aaa-tacacs.md -- the servers of subscriber logins in show aaa servers
// Related: register.go -- activateRadiusConfig

package l2tpauthradius

import (
	"testing"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/l2tp"
)

// VALIDATES: the RADIUS servers of subscriber logins are rows of show aaa
// servers, under the purpose "subscriber", and the accounting servers are not.
// PREVENTS: a dead subscriber server the operator cannot see, and one listed as
// a server of operator logins.
func TestSubscriberServersAreListed(t *testing.T) {
	cfg := parseRADIUSConfigText(t, "                address 192.0.2.1\n"+
		"                port 1812\n                key testing123\n")
	if err := activateRadiusConfig(cfg, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if client := authInstance.swapClient(nil, "", "", nil, ""); client != nil {
			if err := client.Close(); err != nil {
				t.Errorf("close the subscriber client: %v", err)
			}
		}
		// The accountant owns its client and closes the replaced one.
		acctInstance.setClient(nil, "", 0, "", nil, "")
		l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
	})

	states := aaa.ServerStates()
	if len(states) != 1 {
		t.Fatalf("show aaa servers lists %d servers, want the one authentication server: %+v", len(states), states)
	}
	got := states[0]
	if got.Protocol != "radius" {
		t.Errorf("protocol = %q, want radius", got.Protocol)
	}
	if got.Purpose != aaa.PurposeSubscriber {
		t.Errorf("purpose = %q, want %q", got.Purpose, aaa.PurposeSubscriber)
	}
	if got.Address != "192.0.2.1:1812" {
		t.Errorf("server = %q, want 192.0.2.1:1812", got.Address)
	}
	if got.Down {
		t.Error("a server nobody asked is up")
	}
}
