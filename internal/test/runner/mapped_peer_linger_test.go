// Design: docs/architecture/testing/ci-format.md -- observer completion barriers
// Related: peer_contract.go -- validateMappedPeerLingers, the guard under test

package runner

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/fixturedecl"
)

// TestMappedPeerUnderASelfStoppingFixtureMustLinger proves the parse guard
// refuses the one shape that races, and leaves its three neighbors alone.
//
// VALIDATES: a conn_map check peer without option=linger is refused when a
// fixture of the same file stops the daemon, and the refusal names the option.
// PREVENTS: a file whose peer closes every session at its last expectation while
// the observer still waits for what ze sends on them, which passes on an idle
// machine and goes red on a loaded one.
func TestMappedPeerUnderASelfStoppingFixtureMustLinger(t *testing.T) {
	declareSelfStopFixture.Do(func() { fixturedecl.DeclareStopsDaemon(selfStopFixtureName) })
	const (
		expectation = "expect=bgp:conn=1:seq=1:contains=180A0000\n"
		mapped      = "option=tcp_connections:value=2\noption=conn_map:value=remote-ip\n"
		linger      = "option=linger:value=true\n"
	)
	stops := fixturedecl.Command + " " + selfStopFixtureName + " stages.script"
	leaves := fixturedecl.Command + " runner-test/declares-nothing stages.script"

	for _, tc := range []struct {
		name    string
		block   string
		fixture string
		refused bool
	}{
		{"mapped peer that closes first", mapped + expectation, stops, true},
		{"mapped peer that lingers", mapped + linger + expectation, stops, false},
		{"fixture that leaves the end to the runner", mapped + expectation, leaves, false},
		{"peer that serves its connections in turn", expectation, stops, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &Record{
				StdinBlocks: map[string][]byte{
					"peer":   []byte(tc.block),
					"ze-bgp": observerConfig(tc.fixture),
				},
				RunCommands: []RunCommand{{Exec: "le test peer --port 1179", Stdin: "peer"}},
			}
			err := validateMappedPeerLingers(rec)
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "option=linger:value=true")
		})
	}
}
