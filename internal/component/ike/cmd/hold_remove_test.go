// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-1, AC-2: what `ze ipsec hold remove`
// answers, and its exit code, in each case.
// PREVENTS: a command that changes the kernel although its line has a mistake, a refusal that
// does not name the holder or the way on, and a half removal that reads as a whole one.
// METHOD: the function that changes the kernel is a stand-in, so it runs on every system.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

// typeHoldRemove types the command and answers what the operator sees. calls counts how often
// the kernel was asked for a change.
func typeHoldRemove(line string, removed dataplane.RemovedRules, err error) (code, calls int, stdout, stderr string) {
	var out, problems strings.Builder
	code = runHoldRemove(strings.Fields(line), &out, &problems, func(func()) (dataplane.RemovedRules, error) {
		calls++
		return removed, err
	})
	return code, calls, out.String(), problems.String()
}

func removedFixture(t *testing.T) dataplane.RemovedRules {
	t.Helper()
	prefix := func(text string) *net.IPNet {
		_, n, err := net.ParseCIDR(text)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	src, dst := prefix("10.1.0.0/16"), prefix("10.2.0.0/16")
	return dataplane.RemovedRules{
		Policies: []dataplane.PolicyInfo{
			{
				Src: src, Dst: dst, Dir: dataplane.SADirOut, Action: dataplane.SPActionProtect,
				TunnelSrc: net.ParseIP("192.0.2.1"), TunnelDst: net.ParseIP("203.0.113.2"),
			},
			{Src: src, Dst: dst, Dir: dataplane.SADirOut, Action: dataplane.SPActionDiscard},
		},
		SAs: []dataplane.SAInfo{{
			SPI: 4242, Dir: dataplane.SADirOut, Src: net.ParseIP("192.0.2.1"), Dst: net.ParseIP("203.0.113.2"),
		}},
	}
}

func TestHoldRemoveIsRegistered(t *testing.T) {
	if registry.LookupRoot("ipsec") == nil {
		t.Fatal("`ze ipsec` has no handler")
	}
}

func TestHoldRemoveAnswersWhatWent(t *testing.T) {
	code, calls, stdout, stderr := typeHoldRemove("hold remove", removedFixture(t), nil)
	if code != 0 || calls != 1 || stderr != "" {
		t.Fatalf("exit %d after %d calls, stderr %q", code, calls, stderr)
	}
	for _, want := range []string{
		"removed policy out protect 10.1.0.0/16 -> 10.2.0.0/16 through 192.0.2.1 -> 203.0.113.2\n",
		"removed policy out discard 10.1.0.0/16 -> 10.2.0.0/16\n",
		"removed sa out 192.0.2.1 -> 203.0.113.2 spi 4242\n",
		"without protection",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the answer does not say %q:\n%s", want, stdout)
		}
	}

	if strings.Contains(stdout, "forwards what no policy names") {
		t.Errorf("the answer names a forwarding default that did not change:\n%s", stdout)
	}

	code, _, stdout, _ = typeHoldRemove("hold remove", dataplane.RemovedRules{}, nil)
	if code != 0 || !strings.Contains(stdout, "holds no IPsec rules of Ze") {
		t.Errorf("without rules: exit %d, %q", code, stdout)
	}

	opened := removedFixture(t)
	opened.ForwardingAccepted = true
	if _, _, stdout, _ = typeHoldRemove("hold remove", opened, nil); !strings.Contains(stdout, "The kernel now forwards what no policy names") {
		t.Errorf("the answer does not name the new forwarding default:\n%s", stdout)
	}
	requireRemovedJSON(t, opened, "accept")
	requireRemovedJSON(t, removedFixture(t), "unchanged")
}

// requireRemovedJSON types the command with `| json` and judges the object that it answers.
func requireRemovedJSON(t *testing.T, removed dataplane.RemovedRules, forwarding string) {
	t.Helper()
	code, _, stdout, stderr := typeHoldRemove("hold remove | json", removed, nil)
	if code != 0 {
		t.Fatalf("| json: exit %d, %s", code, stderr)
	}
	var answer struct {
		Removed    []map[string]any `json:"removed"`
		Forwarding string           `json:"forwarding-default"`
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("| json is no JSON: %v\n%s", err, stdout)
	}
	if len(answer.Removed) != 3 || answer.Removed[0]["kind"] != "policy" || answer.Removed[2]["kind"] != "sa" {
		t.Errorf("| json answers %v", answer.Removed)
	}
	if answer.Forwarding != forwarding {
		t.Errorf("| json answers the forwarding default %q, want %q", answer.Forwarding, forwarding)
	}
}

// VALIDATES: the wait is announced before it begins, and away from the answer that a pipe reads.
// PREVENTS: an operator who takes the command for one that hangs.
func TestHoldRemoveSaysThatItWaits(t *testing.T) {
	var out, problems strings.Builder
	code := runHoldRemove([]string{"hold", "remove"}, &out, &problems, func(waits func()) (dataplane.RemovedRules, error) {
		waits()
		if !strings.Contains(problems.String(), "watches for 5 seconds whether an IPsec engine uses them") {
			t.Errorf("before the wait the command says %q", problems.String())
		}
		return removedFixture(t), nil
	})
	if code != 0 || strings.Contains(out.String(), "watches") {
		t.Errorf("exit %d, and the answer is %q", code, out.String())
	}
}

func TestHoldRemoveChangesNothingOnAMistake(t *testing.T) {
	for line, want := range map[string]struct {
		code int
		say  string
	}{
		"":                       {1, "hold remove"},
		"hold":                   {1, "hold remove"},
		"hold remove all":        {1, `does not know "all"`},
		"remove":                 {1, `does not know "remove"`},
		"hold remove --force":    {1, `does not know "--force"`},
		"hold remove | nonsense": {1, "nonsense"},
		"help":                   {0, ""},
		"hold remove --help":     {0, ""},
	} {
		code, calls, _, stderr := typeHoldRemove(line, dataplane.RemovedRules{}, nil)
		if calls != 0 {
			t.Errorf("`ze ipsec %s` asked the kernel for a change", line)
		}
		if code != want.code || !strings.Contains(stderr, want.say) {
			t.Errorf("`ze ipsec %s`: exit %d, %q, want %d and %q", line, code, stderr, want.code, want.say)
		}
	}
}

func TestHoldRemoveSaysWhyItRefuses(t *testing.T) {
	holder := dataplane.RulesHolder{PID: 812, Process: "ze", User: "ze", Trusted: true}
	stranger := dataplane.RulesHolder{PID: 977, Process: "python3", User: "mallory"}
	tests := []struct {
		name    string
		removed dataplane.RemovedRules
		err     error
		say     []string
	}{
		{"an engine", dataplane.RemovedRules{}, &dataplane.RulesInUseError{Holder: holder},
			[]string{"process 812 (ze) of user ze uses them", "Nothing was changed", "fix: delete vpn ipsec\ncommit"}},
		{"another user", dataplane.RemovedRules{}, &dataplane.RulesInUseError{Holder: stranger},
			[]string{"cannot tell whether process 977 (python3) of user mallory", "Nothing was changed", "fix: ps -fp 977"}},
		{"no right", dataplane.RemovedRules{}, fmt.Errorf("list: %w", syscall.EPERM),
			[]string{"CAP_NET_ADMIN", "fix: sudo ze ipsec hold remove"}},
		{"another system", dataplane.RemovedRules{}, fmt.Errorf("%w: darwin", dataplane.ErrNotSupported),
			[]string{"Linux kernel only"}},
		{"half way", removedFixture(t), errors.New("device busy"),
			[]string{"half way", "listed above", "device busy", "fix: sudo ze ipsec hold remove"}},
		{"no right half way", removedFixture(t), fmt.Errorf("delete: %w", syscall.EPERM),
			[]string{"half way", "listed above", "fix: sudo ze ipsec hold remove"}},
		{"only the forwarding default changed", dataplane.RemovedRules{ForwardingAccepted: true}, errors.New("device busy"),
			[]string{"half way", "listed above"}},
		{"nothing changed", dataplane.RemovedRules{}, errors.New("device busy"),
			[]string{"nothing was changed", "fix: sudo dmesg"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stdout, stderr := typeHoldRemove("hold remove", tt.removed, tt.err)
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			for _, want := range tt.say {
				if !strings.Contains(stderr, want) {
					t.Errorf("the refusal does not say %q:\n%s", want, stderr)
				}
			}
			if tt.removed.ForwardingAccepted && !strings.Contains(stdout, "now forwards") {
				t.Errorf("the forwarding default that changed is not listed: %q", stdout)
			}
			if len(tt.removed.Policies) > 0 && strings.Contains(strings.ToLower(stderr), "nothing was changed") {
				t.Errorf("the refusal denies what went: %s", stderr)
			}
			if listed := strings.Contains(stdout, "removed policy"); listed != (len(tt.removed.Policies) > 0) {
				t.Errorf("what went before the refusal: %q", stdout)
			}
		})
	}
}
