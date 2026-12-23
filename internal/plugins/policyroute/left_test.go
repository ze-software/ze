// Design: docs/architecture/policyroute/policy-routing.md -- policy routing an earlier process left
// Related: left.go -- removeLeftAtStart
// Related: register_doctor_codes.go -- checkLeftPolicy

package policyroute

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// captureLeftLog reads the log of the boot effect at the default level.
func captureLeftLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	previous := leftLogger
	leftLogger = func() *slog.Logger { return slogutil.LoggerWithOutput("policy.routes", "warn", &out) }
	t.Cleanup(func() { leftLogger = previous })
	return &out
}

// leftKernel holds what a killed ze leaves: the table, two rules and one route.
func leftKernel() *fakeKernel {
	return &fakeKernel{
		table: &firewall.Table{Name: policyRoutingTable, Chains: []firewall.Chain{{}}},
		rules: []ipRuleSpec{
			{Priority: 10000, Mark: 0x50000, Mask: 0xFFFFFFFF, Table: 2000},
			{Priority: 10001, Mark: 0x50001, Mask: 0xFFFFFFFF, Table: 100, IsV6: true},
		},
		routes: []autoRouteSpec{{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.1")}},
	}
}

const (
	leftTableName = "table inet ze_pr"
	leftRuleName  = "routing rule priority 10000 fwmark 0x50000/0xffffffff table 2000"
	leftRule6Name = "IPv6 routing rule priority 10001 fwmark 0x50001/0xffffffff table 100"
	leftRouteName = "route default via 192.0.2.1 table 2000"
)

// VALIDATES: a start with no policy removes the table, then the rules, then the routes an
// earlier process left, and logs one warning that names each. It writes nothing when
// nothing was left or a policy is installed. A delete that fails stops nothing, is not in
// that line, and is a doctor finding until the object is gone.
// PREVENTS: the drop rules of a crashed ze staying in the kernel without a word.
func TestLeftPolicyRemovedAtStart(t *testing.T) {
	t.Run("everything goes", func(t *testing.T) {
		out := captureLeftLog(t)
		k := leftKernel()
		s := newFakeState(k)
		s.reconcile = func() error { t.Error("the boot effect reached the firewall registry"); return nil }
		s.removeLeftAtStart()
		if k.table != nil || len(k.rules)+len(k.routes) != 0 {
			t.Fatalf("still there: table %v, rules %+v, routes %+v", k.table, k.rules, k.routes)
		}
		if k.writes[0] != "del table" || !strings.HasPrefix(k.writes[len(k.writes)-1], "del route") {
			t.Errorf("writes %q: want the table first and the routes last", k.writes)
		}
		if got := strings.Count(out.String(), "\n"); got != 1 {
			t.Errorf("the log has %d lines, want 1:\n%s", got, out)
		}
		for _, text := range []string{codePolicyRouteLeft, leftTableName, leftRuleName, leftRule6Name, leftRouteName, "another ze that still runs"} {
			if !strings.Contains(out.String(), text) {
				t.Errorf("the log does not say %q:\n%s", text, out)
			}
		}
	})

	for name, k := range map[string]*fakeKernel{
		"a table that only drops":    {table: leftKernel().table},
		"a route whose rule is gone": {routes: leftKernel().routes},
		"rules alone":                {rules: leftKernel().rules},
	} {
		t.Run(name, func(t *testing.T) {
			out := captureLeftLog(t)
			newFakeState(k).removeLeftAtStart()
			if k.table != nil || len(k.rules)+len(k.routes) != 0 || out.Len() == 0 {
				t.Errorf("still there: table %v, rules %+v, routes %+v; log %q", k.table, k.rules, k.routes, out)
			}
		})
	}

	t.Run("nothing was left", func(t *testing.T) {
		out := captureLeftLog(t)
		k := &fakeKernel{}
		newFakeState(k).removeLeftAtStart()
		if len(k.writes) != 0 || out.Len() != 0 {
			t.Errorf("writes %q and log %q, want none", k.writes, out)
		}
	})

	t.Run("a policy is installed", func(t *testing.T) {
		out := captureLeftLog(t)
		k := newFakeKernel("192.0.2.1")
		s := newFakeState(k)
		if err := s.install([]PolicyRoute{steering("p", "192.0.2.1")}, nil); err != nil {
			t.Fatal(err)
		}
		k.writes = nil
		s.removeLeftAtStart()
		if len(k.writes) != 0 || out.Len() != 0 {
			t.Errorf("writes %q and log %q, want none", k.writes, out)
		}
		if found := s.checkLeftPolicy(); len(found) != 0 {
			t.Errorf("findings = %+v, want none", found)
		}
	})

	for prefix, name := range map[string]string{
		"del table":               leftTableName,
		"del rule priority 10000": leftRuleName,
		"del route":               leftRouteName,
	} {
		t.Run("refused at "+prefix, func(t *testing.T) {
			out := captureLeftLog(t)
			k := leftKernel()
			k.fail = func(write string) error {
				if strings.HasPrefix(write, prefix) {
					return errors.New("refused by the test")
				}
				return nil
			}
			s := newFakeState(k)
			s.removeLeftAtStart()
			if len(k.writes) != 3 {
				t.Errorf("writes %q, want the three other deletes", k.writes)
			}
			for line := range strings.Lines(out.String()) {
				if strings.Contains(line, "removed the policy routing") && strings.Contains(line, name) {
					t.Errorf("the log names %q as removed: %s", name, line)
				}
			}
			found := s.checkLeftPolicy()
			if len(found) != 1 {
				t.Fatalf("findings = %+v, want one", found)
			}
			for _, text := range []string{name, "refused by the test"} {
				if !strings.Contains(found[0].Message, text) {
					t.Errorf("finding %q does not say %q", found[0].Message, text)
				}
			}
			if !strings.Contains(found[0].Fix, " del") {
				t.Errorf("fix = %q, want the command that deletes %s", found[0].Fix, name)
			}
			k.table, k.rules, k.routes = nil, nil, nil
			if found := s.checkLeftPolicy(); len(found) != 0 {
				t.Errorf("findings after the object went = %+v, want none", found)
			}
		})
	}

	t.Run("no right to read nftables", func(t *testing.T) {
		out := captureLeftLog(t)
		s := newFakeState(&fakeKernel{tableErr: errTableUnseen})
		s.removeLeftAtStart()
		if !strings.Contains(out.String(), "cannot tell") {
			t.Errorf("log = %q, want that the table cannot be seen", out)
		}
		if found := s.checkLeftPolicy(); len(found) != 0 {
			t.Errorf("findings = %+v, want none for a table that cannot be seen", found)
		}
	})

	t.Run("another system", func(t *testing.T) {
		out := captureLeftLog(t)
		s := &policyState{openKernel: func() (policyKernel, error) { return nil, errNeedsLinux }}
		s.removeLeftAtStart()
		if found := s.checkLeftPolicy(); len(found) != 0 || out.Len() != 0 {
			t.Errorf("findings %+v and log %q, want none outside Linux", found, out)
		}
	})
}

// policyRouteBlock matches a policy block that has a route, on one line or more. Groups and
// other entries can come before the route, with blocks of their own inside.
var policyRouteBlock = regexp.MustCompile(`policy\s*\{(?:[^{}]|\{(?:[^{}]|\{[^{}]*\})*\})*?\broute\s+[^\s{]+\s*\{`)

// sharesItsNamespace reports whether the .ci text puts policy routing in the kernel and
// does not ask for a network namespace of its own.
func sharesItsNamespace(text string) bool {
	var options []string
	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, "option=") {
			options = append(options, line)
		}
	}
	has := func(what string) bool {
		return slices.ContainsFunc(options, func(line string) bool { return strings.Contains(line, what) })
	}
	return has("net-admin") && policyRouteBlock.MatchString(text) && !has("option=netns-link:")
}

// VALIDATES: each functional test that needs net-admin and configures a policy route
// declares netns-link, so it runs in a network namespace of its own.
// PREVENTS: a daemon of another test with no policy removing the policy routing of one that
// runs beside it, which its start does since the boot effect exists.
func TestPolicyRouteTestsHaveOwnNamespace(t *testing.T) {
	const forgotten = "option=needs-linux:caps=net-admin\npolicy {\n    route web {\n"
	if !sharesItsNamespace(forgotten) {
		t.Fatal("the check does not see a test that forgets the option")
	}
	const behindGroup = "option=needs-linux:caps=net-admin\npolicy {\n    address-group a {\n        cidr [ 192.0.2.1 ];\n    }\n    route web {\n"
	if !sharesItsNamespace(behindGroup) {
		t.Fatal("the check does not see a route that comes after a group")
	}
	if sharesItsNamespace(forgotten + "option=netns-link:name=lnk0:address=192.0.2.1/24\n") {
		t.Fatal("the check names a test that has the option")
	}

	covered := 0
	err := filepath.WalkDir("../../../test", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "draft" { // Tests no suite runs yet.
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".ci" {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if sharesItsNamespace(string(text)) {
			t.Errorf("%s configures a policy route with net-admin and does not declare option=netns-link", path)
		}
		if strings.Contains(string(text), "\noption=netns-link:") && policyRouteBlock.Match(text) {
			covered++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if covered == 0 {
		t.Error("the walk met no test of policy routing, so it proves nothing")
	}
}
