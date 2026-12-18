// Design: docs/architecture/testing/interop.md -- the interval in which an LLGR source goes DOWN.
// Related: check_llgr.go -- llgrLoseSource, which measures it.
package bgp

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// TestLLGRSourceLossIsMeasuredFromZeState runs the loss against a Docker host
// whose orders are slow, in virtual time.
//
// VALIDATES: the interval llgrLoseSource answers always holds the close of the
// source, and it stays inside the observation margin however long the order takes,
// up to the source's loss delay. An order slower than that leaves an interval wider
// than the margin, which the checker refuses.
// PREVENTS: the red of 2026-12-18 on a loaded server, "source DOWN fence took
// 6.363614074s", where the time `docker kill` took was counted as Ze's.
func TestLLGRSourceLossIsMeasuredFromZeState(t *testing.T) {
	for _, test := range []struct {
		name               string
		reaching, retiring time.Duration
		inside             bool
	}{
		{"prompt order", 100 * time.Millisecond, 100 * time.Millisecond, true},
		{"order slow to reach the source", 6 * time.Second, 0, true},
		{"order slow to return", 0, 6 * time.Second, true},
		{"order returns after the close", 0, llgrLossDelay + time.Second, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				lab := &llgrLossLab{reaching: test.reaching, retiring: test.retiring}
				check := &interoplab.CheckContext{
					Network: interoplab.Network{IPv4: netip.MustParsePrefix("10.254.7.0/24")},
					Lab:     lab,
				}
				loss, down, err := llgrLoseSource(t.Context(), check, peerSpeaker, 10)
				if err != nil {
					t.Fatalf("llgrLoseSource: %v", err)
				}
				if loss.After(lab.closed) {
					t.Fatalf("loss is %s after the close", loss.Sub(lab.closed))
				}
				if down.Before(lab.closed) {
					t.Fatalf("down is %s before the close", lab.closed.Sub(down))
				}
				if inside := down.Sub(loss) <= llgrObservationMargin; inside != test.inside {
					t.Fatalf("interval = %s, inside the %s margin = %v, want %v", down.Sub(loss), llgrObservationMargin, inside, test.inside)
				}
			})
		})
	}
}

// llgrLossLab is a source that closes llgrLossDelay after the order reaches it, and
// a Ze that sees the close at once. Each query takes 300 ms.
type llgrLossLab struct {
	noEvidenceLab
	// reaching is how long the order takes to reach the source, and retiring how
	// long it then takes to return.
	reaching, retiring time.Duration
	closed             time.Time
}

func (lab *llgrLossLab) Signal(_ context.Context, peer, signal string) error {
	if peer != peerSpeaker || signal != "USR1" {
		return fmt.Errorf("unexpected order %s to %s", signal, peer)
	}
	time.Sleep(lab.reaching)
	lab.closed = time.Now().Add(llgrLossDelay)
	time.Sleep(lab.retiring)
	return nil
}

func (lab *llgrLossLab) Query(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (string, error) {
	if peer != "ze" {
		return "", fmt.Errorf("unexpected query %v of %s", command, peer)
	}
	time.Sleep(150 * time.Millisecond)
	state := peerStateEstablished
	if !time.Now().Before(lab.closed) {
		state = "connecting"
	}
	time.Sleep(150 * time.Millisecond)
	return fmt.Sprintf(`[{"address":"10.254.7.10","peer-state":%q}]`, state), nil
}
