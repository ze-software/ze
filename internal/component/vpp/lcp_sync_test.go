// Design: docs/research/vpp-deployment-reference.md -- what lcp-sync copies, and when
// Related: lcp_sync.go -- the command under test
package vpp

import (
	"errors"
	"testing"
)

// VALIDATES: AC-11. VPP gets exactly the command that copies the state of every pair, once, and a
// zero result is success.
// PREVENTS: a Linux device without the addresses its interface had before it.
// MUTATION: any other text in lcpSyncCommand, such as "off", which stops the copy.
func TestSyncLCPPairsSendsTheCommand(t *testing.T) {
	stream := &startupCLITestStream{reply: &startupCLIReply{}}
	owner, _ := startupCLITestOwner(t, stream)
	if err := SyncLCPPairs(t.Context(), owner, 7); err != nil {
		t.Fatal(err)
	}
	request, ok := stream.request.(*startupCLIRequest)
	if !ok {
		t.Fatalf("wrong request %T", stream.request)
	}
	if request.Cmd != "lcp lcp-sync on" {
		t.Errorf("command %q", request.Cmd)
	}
	if stream.sends != 1 {
		t.Errorf("the command was sent %d times", stream.sends)
	}
}

// VALIDATES: the command has the checks of the startup file: a result other than zero, a failed
// receive and a replaced connection are errors that keep their cause.
// PREVENTS: an apply that reports addresses in place which VPP did not copy.
// MUTATION: returning nil from SyncLCPPairs after an error of executeCLI.
func TestSyncLCPPairsReturnsTheFailure(t *testing.T) {
	lost := errors.New("the API connection was lost")
	for _, tt := range []struct {
		name       string
		stream     *startupCLITestStream
		generation uint64
		want       error
	}{
		{name: "VPP refuses the command", stream: &startupCLITestStream{reply: &startupCLIReply{Retval: -7}}, generation: 7},
		{name: "no reply", stream: &startupCLITestStream{receiveError: lost}, generation: 7, want: lost},
		{name: "another connection", stream: &startupCLITestStream{reply: &startupCLIReply{}}, generation: 6, want: errVppGenerationChanged},
	} {
		t.Run(tt.name, func(t *testing.T) {
			owner, _ := startupCLITestOwner(t, tt.stream)
			err := SyncLCPPairs(t.Context(), owner, tt.generation)
			if err == nil {
				t.Fatal("a copy that did not complete was reported as done")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("the cause was lost: %v", err)
			}
		})
	}
}
