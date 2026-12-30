// Design: docs/research/vpp-deployment-reference.md -- tests for pidfd-anchored cgroup resolution and unit membership.

package systemdunit

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestProcessUnitFromCgroup exercises cgroup v2 unified and hybrid v1+v2
// parsing, sub-cgroup matching, user-manager spoof rejection, and fail-closed
// pidfd liveness verification after reading `/proc/<pid>/cgroup`.
//
// VALIDATES: spec-vpp-failure-lifecycle Phase 4a (D-3): cgroup paths from
// unified and hybrid hierarchies resolve accurately, child cgroups match while
// user-manager and sibling paths are rejected, and a pidfd exit between read
// and verification fails closed without ever touching `/proc/<pid>/exe` or MainPID.
// PREVENTS: user-manager cgroup spoofing, hybrid cgroup mis-parsing returning
// "/", and TOCTOU PID-reuse races accepting an exited process.
func TestProcessUnitFromCgroup(t *testing.T) {
	t.Run("cgroup-v2-unified-and-hybrid-v1-v2", func(t *testing.T) {
		unified := []byte("0::/system.slice/ze-vpp@26.12.1.service\n")
		got, err := ParseCgroupPath(unified)
		if err != nil || got != "/system.slice/ze-vpp@26.12.1.service" {
			t.Fatalf("unified ParseCgroupPath = (%q, %v), want (/system.slice/ze-vpp@26.12.1.service, nil)", got, err)
		}

		hybridWithRootV2 := []byte("12:memory:/system.slice/ze-vpp@26.12.1.service\n1:name=systemd:/system.slice/ze-vpp@26.12.1.service\n0::/\n")
		got, err = ParseCgroupPath(hybridWithRootV2)
		if err != nil || got != "/system.slice/ze-vpp@26.12.1.service" {
			t.Fatalf("hybrid ParseCgroupPath = (%q, %v), want (/system.slice/ze-vpp@26.12.1.service, nil)", got, err)
		}

		v1Alone := []byte("4:cpu,cpuacct:/other\n1:name=systemd:/system.slice/ze-vpp@26.12.1.service\n")
		got, err = ParseCgroupPath(v1Alone)
		if err != nil || got != "/system.slice/ze-vpp@26.12.1.service" {
			t.Fatalf("v1 alone ParseCgroupPath = (%q, %v), want (/system.slice/ze-vpp@26.12.1.service, nil)", got, err)
		}

		rootOnly := []byte("0::/\n")
		got, err = ParseCgroupPath(rootOnly)
		if err != nil || got != "/" {
			t.Fatalf("rootOnly ParseCgroupPath = (%q, %v), want (\"/\", nil)", got, err)
		}

		for _, bad := range [][]byte{
			[]byte(""),
			[]byte("   \n"),
			[]byte("2:memory:/system.slice/ze-vpp@26.12.1.service\n"),
			[]byte("0::relative/path\n"),
			[]byte("malformed\n"),
		} {
			if path, err := ParseCgroupPath(bad); err == nil {
				t.Fatalf("ParseCgroupPath(%q) = (%q, nil), want error", bad, path)
			}
		}
	})

	t.Run("matches-control-group-and-rejects-user-spoof", func(t *testing.T) {
		const expectedUnitCG = "/system.slice/ze-vpp@26.12.1.service"

		if !MatchesControlGroup("/system.slice/ze-vpp@26.12.1.service", expectedUnitCG) {
			t.Fatal("exact cgroup match failed")
		}
		if !MatchesControlGroup("/system.slice/ze-vpp@26.12.1.service/worker", expectedUnitCG) {
			t.Fatal("child sub-cgroup match failed")
		}
		if MatchesControlGroup("/system.slice/other.service", expectedUnitCG) {
			t.Fatal("outside-unit cgroup matched")
		}
		if MatchesControlGroup("/system.slice/ze-vpp@26.12.1.service2", expectedUnitCG) {
			t.Fatal("sibling prefix cgroup matched")
		}
		if MatchesControlGroup("/user.slice/user-1000.slice/user@1000.service/ze-vpp@26.12.1.service", expectedUnitCG) {
			t.Fatal("user-manager spoof cgroup matched system unit")
		}
		if MatchesControlGroup("/", expectedUnitCG) {
			t.Fatal("root cgroup matched")
		}
		if MatchesControlGroup(expectedUnitCG, "/") {
			t.Fatal("root unit cgroup matched")
		}
	})

	t.Run("unit-from-cgroup-path", func(t *testing.T) {
		unit, ok := UnitFromCgroupPath("/system.slice/ze-vpp@26.12.1.service")
		if !ok || unit != "ze-vpp@26.12.1.service" {
			t.Fatalf("UnitFromCgroupPath system.slice = (%q, %v), want (ze-vpp@26.12.1.service, true)", unit, ok)
		}
		unit, ok = UnitFromCgroupPath(`/system.slice/system-ze\x2dvpp.slice/ze-vpp@26.12.1.service/worker`)
		if !ok || unit != "ze-vpp@26.12.1.service" {
			t.Fatalf("UnitFromCgroupPath nested slice = (%q, %v), want (ze-vpp@26.12.1.service, true)", unit, ok)
		}
		unit, ok = UnitFromCgroupPath("/init.scope")
		if !ok || unit != "init.scope" {
			t.Fatalf("UnitFromCgroupPath init.scope = (%q, %v), want (init.scope, true)", unit, ok)
		}
		unit, ok = UnitFromCgroupPath("/user.slice/user-1000.slice/user@1000.service/ze-vpp@26.12.1.service")
		if ok || unit != "" {
			t.Fatalf("UnitFromCgroupPath user.slice = (%q, %v), want (\"\", false)", unit, ok)
		}
		unit, ok = UnitFromCgroupPath("/")
		if ok || unit != "" {
			t.Fatalf("UnitFromCgroupPath root = (%q, %v), want (\"\", false)", unit, ok)
		}
	})

	t.Run("pidfd-liveness-checked-after-read-and-fails-closed", func(t *testing.T) {
		var order []string
		readFn := func(path string) ([]byte, error) {
			if path != "/proc/4312/cgroup" {
				t.Fatalf("unexpected procfs path %q (must read only /proc/<pid>/cgroup)", path)
			}
			order = append(order, "read")
			return []byte("0::/system.slice/ze-vpp@26.12.1.service\n"), nil
		}
		aliveErr := errors.New("pidfd exited: ESRCH")
		checkFn := func() error {
			order = append(order, "alive")
			return aliveErr
		}

		cg, err := readProcessCgroupUnderPidfdWith(4312, readFn, checkFn)
		if !errors.Is(err, aliveErr) || cg != "" {
			t.Fatalf("readProcessCgroupUnderPidfdWith after exit = (%q, %v), want error wrapping %v", cg, err, aliveErr)
		}
		if strings.Join(order, ",") != "read,alive" {
			t.Fatalf("operation order = %v, want [read alive]", order)
		}

		if _, err := ReadProcessCgroupUnderPidfd(0, func() error { return nil }); err == nil {
			t.Fatal("pid <= 0 succeeded, want error")
		}
		if _, err := ReadProcessCgroupUnderPidfd(4312, nil); err == nil {
			t.Fatal("nil checkAlive succeeded, want error")
		}
	})

	t.Run("in-unit-under-pidfd", func(t *testing.T) {
		prev := runSystemctl
		t.Cleanup(func() { runSystemctl = prev })

		var unitResponse string
		runSystemctl = func(_ context.Context, _ int, args ...string) ([]byte, error) {
			for _, arg := range args {
				if arg == "MainPID" {
					t.Fatalf("InUnitUnderPidfd queried MainPID: %v", args)
				}
			}
			return []byte(unitResponse), nil
		}

		unitResponse = "ControlGroup=/system.slice/ze-vpp@26.12.1.service\n"
		readMatch := func(string) ([]byte, error) {
			return []byte("0::/system.slice/ze-vpp@26.12.1.service\n"), nil
		}
		inUnit, cg, err := inUnitUnderPidfdWith(context.Background(), 4312, "ze-vpp@26.12.1.service", readMatch, func() error { return nil })
		if err != nil || !inUnit || cg != "/system.slice/ze-vpp@26.12.1.service" {
			t.Fatalf("InUnitUnderPidfd matching = (%v, %q, %v), want (true, /system.slice/ze-vpp@26.12.1.service, nil)", inUnit, cg, err)
		}

		readSpoof := func(string) ([]byte, error) {
			return []byte("0::/user.slice/user-1000.slice/user@1000.service/ze-vpp@26.12.1.service\n"), nil
		}
		inUnit, cg, err = inUnitUnderPidfdWith(context.Background(), 4312, "ze-vpp@26.12.1.service", readSpoof, func() error { return nil })
		if err != nil || inUnit || cg != "/user.slice/user-1000.slice/user@1000.service/ze-vpp@26.12.1.service" {
			t.Fatalf("InUnitUnderPidfd spoof = (%v, %q, %v), want (false, user.slice path, nil)", inUnit, cg, err)
		}

		unitResponse = "ControlGroup=\n"
		if inUnit, _, err := inUnitUnderPidfdWith(context.Background(), 4312, "ze-vpp@26.12.1.service", readMatch, func() error { return nil }); err == nil || inUnit {
			t.Fatalf("InUnitUnderPidfd empty ControlGroup = (%v, %v), want fail closed error", inUnit, err)
		}

		unitResponse = ""
		if inUnit, _, err := inUnitUnderPidfdWith(context.Background(), 4312, "ze-vpp@26.12.1.service", readMatch, func() error { return nil }); err == nil || inUnit {
			t.Fatalf("InUnitUnderPidfd missing ControlGroup = (%v, %v), want fail closed error", inUnit, err)
		}
	})
}
