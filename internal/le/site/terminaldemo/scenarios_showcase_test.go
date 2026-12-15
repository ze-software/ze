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
		{"ready", `[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","name":"frr","state":"established","peer-state":"established"}]`, true},
		{"unrelated-established", `[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","name":"frr","state":"active","peer-state":"passive"},{"address":"127.0.0.4","name":"customer","state":"established","peer-state":"established"}]`, false},
		{"fsm-established-before-admission", `[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","name":"frr","state":"established","peer-state":"connecting"}]`, false},
		{"missing-lifecycle", `[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","name":"frr","state":"established"}]`, false},
		{"missing-frr", `[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"127.0.0.4","name":"customer","state":"established","peer-state":"established"}]`, false},
		{"name-under-retired-peer-key", `[{"address":"127.0.0.2","peer":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","peer":"frr","state":"established","peer-state":"established"}]`, false},
		{"no-rows", `[]`, false},
		{"object-not-list", `{"peers":[{"address":"127.0.0.2","name":"transit","state":"established","peer-state":"established"},{"address":"172.29.0.2","name":"frr","state":"established","peer-state":"established"}]}`, false},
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
