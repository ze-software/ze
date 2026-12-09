package siteterminaldemo

import "testing"

// TestShowcasePeersRequireEachNamedSession checks that readiness associates
// state with the requested peer. An unrelated Established session must not
// substitute for a failed or absent fixture.
func TestShowcasePeersRequireEachNamedSession(t *testing.T) {
	for _, test := range []struct {
		name     string
		document string
		ready    bool
	}{
		{"ready", `{"peers":[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","peer":"frr","state":"established","peer-state":"established"}]}`, true},
		{"unrelated-established", `{"peers":[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","peer":"frr","state":"active","peer-state":"passive"},{"address":"127.0.0.4","peer":"customer","state":"established","peer-state":"established"}]}`, false},
		{"fsm-established-before-admission", `{"peers":[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","peer":"frr","state":"established","peer-state":"connecting"}]}`, false},
		{"missing-lifecycle", `{"peers":[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","peer":"frr","state":"established"}]}`, false},
		{"missing-frr", `{"peers":[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"127.0.0.4","peer":"customer","state":"established","peer-state":"established"}]}`, false},
		{"missing-envelope", `{}`, false},
		{"malformed-answer", `not JSON`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := requireShowcasePeers(test.document, []string{"transit", "frr"})
			if (err == nil) != test.ready {
				t.Fatalf("readiness error = %v, want ready %t", err, test.ready)
			}
		})
	}
}
