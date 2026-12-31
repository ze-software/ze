// Related: reset_command.go -- ResetPeerCommand, ResendCommand, ResendExcludingOwnerCommand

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

// TestResendCommandNamesTheInstance builds the command that sends routes again, for one
// peer and for every peer but one.
//
// VALIDATES: the instance stands after the verb, where the command line reads it, and the
// default instance is not named.
// PREVENTS: a repair that Ze refuses, or that reaches the peer of the same address in the
// default instance.
// Break: in writeInstance, return at once.
func TestResendCommandNamesTheInstance(t *testing.T) {
	for _, test := range []struct{ instance, fam, peer, others string }{
		{"", "", "ze clear bgp rib out 192.0.2.8", "ze clear bgp rib out-excluding-owner owner 701"},
		{"default", "ipv4/unicast", "ze clear bgp rib out 192.0.2.8 family ipv4/unicast",
			"ze clear bgp rib out-excluding-owner owner 701 family ipv4/unicast"},
		{"blue", "ipv4/unicast", "ze clear network instance blue bgp rib out 192.0.2.8 family ipv4/unicast",
			"ze clear network instance blue bgp rib out-excluding-owner owner 701 family ipv4/unicast"},
	} {
		if got := ResendCommand(test.instance, "192.0.2.8", test.fam); got != test.peer {
			t.Errorf("instance %q: %q, want %q", test.instance, got, test.peer)
		}
		if got := ResendExcludingOwnerCommand(test.instance, 701, test.fam); got != test.others {
			t.Errorf("instance %q: %q, want %q", test.instance, got, test.others)
		}
	}
}
