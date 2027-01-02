// Design: docs/architecture/testing/interop.md -- "A spoke whose tunnel is down", the pure judgements of the restart check
// Related: plannedrestart.go -- judgeRestarts, tunnelReplaced, judgeBetween

package ipsec

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a clear packet and every other problem of each restart is named.
// PREVENTS: a run that saw a leak, or saw nothing at all, passing as proof.
func TestJudgeRestarts(t *testing.T) {
	clean := restartSighting{what: "the plugin", problems: []error{nil, nil}}
	if err := judgeRestarts([]restartSighting{clean}); err != nil {
		t.Errorf("a clean run is refused: %v", err)
	}
	if judgeRestarts(nil) == nil {
		t.Error("a run that saw no restart passes")
	}
	err := judgeRestarts([]restartSighting{
		{what: "the plugin", clear: 7},
		{what: "the daemon", clear: 2, problems: []error{nil, errors.New("not back")}},
	})
	if err == nil {
		t.Fatal("two leaks pass")
	}
	for _, want := range []string{"the plugin: 7 packets", "the daemon: 2 packets", "the daemon: not back"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
}

// VALIDATES: a tunnel is back with two SAs of its own and none of before, whatever OSPFv3 has.
// PREVENTS: the SAs of the old engine, or those of OSPFv3, read as the new tunnel.
func TestTunnelReplaced(t *testing.T) {
	const first, second, third, fourth = "0x00000001", "0x00000002", "0x00000003", "0x00000004"
	set := func(spis ...string) map[string]struct{} {
		out := make(map[string]struct{}, len(spis))
		for _, spi := range spis {
			out[spi] = struct{}{}
		}
		return out
	}
	old := set(first, second, restartOSPFSPI, restartAcquireSPI)
	for name, tt := range map[string]struct {
		now  map[string]struct{}
		want bool
	}{
		"replaced":                    {now: set(third, fourth, restartOSPFSPI), want: true},
		"replaced, the kernel waited": {now: set(third, fourth, restartAcquireSPI), want: true},
		"the old one":                 {now: old},
		"one old SA is left":          {now: set(first, third, fourth)},
		"half of it":                  {now: set(third, restartOSPFSPI)},
		"the kernel waits":            {now: set(third, restartAcquireSPI)},
		"nothing but OSPFv3":          {now: set(restartOSPFSPI)},
		"nothing":                     {now: set()},
	} {
		if got := tunnelReplaced(old, tt.now); got != tt.want {
			t.Errorf("%s: replaced is %v, want %v", name, got, tt.want)
		}
	}
}

// VALIDATES: between two engines the kernel has to hold the tunnel entry and no SA of it.
// PREVENTS: rules that went, or a key that stayed, without a word.
func TestJudgeBetween(t *testing.T) {
	const (
		policy = "src 10.0.0.0/8 dst 10.1.0.0/16\n\tdir out priority 2000\n\t" + restartTemplate + "\n"
		sa     = "src 172.28.0.2 dst 172.28.0.3\n\tproto esp spi 0x00000001 reqid 1 mode tunnel\n"
		ospf   = "src :: dst ff02::5\n\tproto esp spi " + restartOSPFSPI + " reqid 0 mode transport\n"
	)
	if err := judgeBetween(policy, ospf); err != nil {
		t.Errorf("the rules without an SA are refused: %v", err)
	}
	for name, tt := range map[string]struct{ policies, states, want string }{
		"no rules":            {want: "no tunnel entry"},
		"a key that outlived": {policies: policy, states: sa, want: "holds 1 SAs of the tunnel"},
	} {
		err := judgeBetween(tt.policies, tt.states)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: the refusal does not say %q: %v", name, tt.want, err)
		}
	}
}

// VALIDATES: the script starts Ze again after the exit status with which Ze asks for it.
// PREVENTS: a scenario in which Ze never comes back, because the two numbers parted.
func TestRestartingZeKnowsTheStatus(t *testing.T) {
	want := `"$status" -ne ` + strconv.Itoa(rpc.DaemonRestartExitStatus) + " "
	if !strings.Contains(restartingZe, want) {
		t.Errorf("the script does not compare with %q:\n%s", want, restartingZe)
	}
}
