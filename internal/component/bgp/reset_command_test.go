// Related: reset_command.go -- ResetPeerCommand

package bgp

import "testing"

// TestResetPeerCommandNamesTheInstance builds the reset of one address in the default
// network instance, under both of its names, and in a named one.
//
// VALIDATES: the command and the message of a named instance carry its name, and those
// of the default instance carry none.
// PREVENTS: a fix that resets the peer of the same address in the default instance.
func TestResetPeerCommandNamesTheInstance(t *testing.T) {
	for _, test := range []struct{ instance, command, peer string }{
		{"", "ze request peer 192.0.2.8 teardown 4", "192.0.2.8"},
		{"default", "ze request peer 192.0.2.8 teardown 4", "192.0.2.8"},
		{"blue", "ze request network instance blue peer 192.0.2.8 teardown 4", "192.0.2.8 of network instance blue"},
	} {
		if got := ResetPeerCommand(test.instance, "192.0.2.8"); got != test.command {
			t.Errorf("instance %q: %q, want %q", test.instance, got, test.command)
		}
		if got := PeerInInstance(test.instance, "192.0.2.8"); got != test.peer {
			t.Errorf("instance %q: %q, want %q", test.instance, got, test.peer)
		}
	}
}
