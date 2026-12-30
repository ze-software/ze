// Design: docs/research/vpp-deployment-reference.md -- tests for fresh systemd unit property queries, timespan parsing, and unit control helpers.

package systemdunit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

const systemctlHelperEnv = "ZE_TEST_SYSTEMCTL_HELPER_MODE"

// TestHelperSystemctlProcess is the subprocess helper invoked by
// buildHelperSystemctlCmd to test stdout cap enforcement, stderr capture, and
// context timeouts in defaultRunSystemctl.
//
// test-asserts-nothing: subprocess helper entry point;
// TestParseUnitProperties exercises bounded output, errors, and timeouts.
func TestHelperSystemctlProcess(t *testing.T) {
	mode := os.Getenv(systemctlHelperEnv)
	if mode == "" {
		return
	}
	switch mode {
	case "exact-cap":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("a"), showMaxBytes)) //nolint:errcheck // test subprocess writing bounded stdout fixture
	case "over-cap":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("a"), showMaxBytes+1)) //nolint:errcheck // test subprocess writing oversized stdout fixture
	case "fail-stderr":
		_, _ = os.Stderr.WriteString("Failed to connect to system scope bus\n") //nolint:errcheck // test subprocess writing stderr fixture
		os.Exit(1)
	case "sleep":
		time.Sleep(5 * time.Second)
	}
	os.Exit(0)
}

func buildHelperSystemctlCmd(mode string) func(context.Context, ...string) *exec.Cmd {
	return func(ctx context.Context, _ ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperSystemctlProcess$")
		cmd.Env = append(os.Environ(), systemctlHelperEnv+"="+mode)
		return cmd
	}
}

// TestParseUnitProperties exercises property parsing, presence-preserving
// accessors, timespan parsing, unit name validation, fresh uncached queries,
// and bounded systemctl command execution.
//
// VALIDATES: spec-vpp-failure-lifecycle Phase 4a: Properties preserves absent vs
// empty vs zero values, ParseTimespan handles every systemd unit and infinity,
// Show/Start/Stop/ResetFailed validate unit names and query afresh with a
// 64 KiB stdout cap.
// PREVENTS: missing properties masquerading as zero NRestarts or zero RestartUSec,
// cached unit reads hiding OS updates, and shell or flag injection via unit names.
func TestParseUnitProperties(t *testing.T) {
	t.Run("all-accessors-and-presence", func(t *testing.T) {
		raw := strings.Join([]string{
			"malformed-line-without-equals",
			"LoadState=loaded",
			"ActiveState=active",
			"SubState=running",
			"Result=success",
			"InvocationID=0123456789abcdef0123456789abcdef",
			"ControlGroup=/system.slice/ze-vpp@26.12.1.service",
			"NRestarts=3",
			"Restart=on-failure",
			"RestartUSec=1min 30s",
			"TimeoutStopUSec=infinity",
			"KillMode=mixed",
			"FragmentPath=/etc/systemd/system/ze-vpp@.service",
			"DropInPaths=/etc/systemd/system/ze-vpp@.service.d/10-mem.conf /run/systemd/system/ze-vpp@.service.d/20-net.conf",
			"ExecStart={ path=/usr/bin/vpp ; argv[]=/usr/bin/vpp -c /run/ze-vpp/startup.conf key=val ; ignore_errors=no }",
			"User=ze",
			"Group=ze",
			"SuccessExitStatus=75",
			"RestartForceExitStatus=75 76",
			"RestartPreventExitStatus=SIGKILL",
			"Requires=sysinit.target network.target",
			"BindsTo=ze-vpp-cards.service",
			"PartOf=ze.service",
			"CustomKey=a=b=c",
		}, "\n") + "\n"

		props := ParseProperties([]byte(raw))

		checkStr := func(name string, got string, ok bool, want string) {
			t.Helper()
			if !ok {
				t.Fatalf("%s reported absent, want %q", name, want)
			}
			if got != want {
				t.Fatalf("%s = %q, want %q", name, got, want)
			}
		}
		checkSlice := func(name string, got []string, ok bool, want []string) {
			t.Helper()
			if !ok {
				t.Fatalf("%s reported absent, want %v", name, want)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s = %v, want %v", name, got, want)
			}
		}

		v, ok := props.LoadState()
		checkStr("LoadState", v, ok, "loaded")
		v, ok = props.ActiveState()
		checkStr("ActiveState", v, ok, "active")
		v, ok = props.SubState()
		checkStr("SubState", v, ok, "running")
		v, ok = props.Result()
		checkStr("Result", v, ok, "success")
		v, ok = props.InvocationID()
		checkStr("InvocationID", v, ok, "0123456789abcdef0123456789abcdef")
		v, ok = props.ControlGroup()
		checkStr("ControlGroup", v, ok, "/system.slice/ze-vpp@26.12.1.service")
		v, ok = props.Restart()
		checkStr("Restart", v, ok, "on-failure")
		v, ok = props.KillMode()
		checkStr("KillMode", v, ok, "mixed")
		v, ok = props.FragmentPath()
		checkStr("FragmentPath", v, ok, "/etc/systemd/system/ze-vpp@.service")
		v, ok = props.ExecStart()
		checkStr("ExecStart", v, ok, "{ path=/usr/bin/vpp ; argv[]=/usr/bin/vpp -c /run/ze-vpp/startup.conf key=val ; ignore_errors=no }")
		v, ok = props.User()
		checkStr("User", v, ok, "ze")
		v, ok = props.Group()
		checkStr("Group", v, ok, "ze")
		v, ok = props.SuccessExitStatus()
		checkStr("SuccessExitStatus", v, ok, "75")
		v, ok = props.RestartForceExitStatus()
		checkStr("RestartForceExitStatus", v, ok, "75 76")
		v, ok = props.RestartPreventExitStatus()
		checkStr("RestartPreventExitStatus", v, ok, "SIGKILL")
		v, ok = props.Get("CustomKey")
		checkStr("CustomKey", v, ok, "a=b=c")

		s, ok := props.DropInPaths()
		checkSlice("DropInPaths", s, ok, []string{
			"/etc/systemd/system/ze-vpp@.service.d/10-mem.conf",
			"/run/systemd/system/ze-vpp@.service.d/20-net.conf",
		})
		s, ok = props.Requires()
		checkSlice("Requires", s, ok, []string{"sysinit.target", "network.target"})
		s, ok = props.BindsTo()
		checkSlice("BindsTo", s, ok, []string{"ze-vpp-cards.service"})
		s, ok = props.PartOf()
		checkSlice("PartOf", s, ok, []string{"ze.service"})

		n, present, err := props.NRestarts()
		if err != nil || !present || n != 3 {
			t.Fatalf("NRestarts() = (%d, %v, %v), want (3, true, nil)", n, present, err)
		}
		span, unlimited, present, err := props.RestartUSec()
		if err != nil || !present || unlimited || span != 90*time.Second {
			t.Fatalf("RestartUSec() = (%v, %v, %v, %v), want (90s, false, true, nil)", span, unlimited, present, err)
		}
		span, unlimited, present, err = props.TimeoutStopUSec()
		if err != nil || !present || !unlimited || span != 0 {
			t.Fatalf("TimeoutStopUSec() = (%v, %v, %v, %v), want (0, true, true, nil)", span, unlimited, present, err)
		}
	})

	t.Run("absent-vs-empty-vs-zero", func(t *testing.T) {
		absent := ParseProperties([]byte("LoadState=loaded\n"))
		if _, ok := absent.ActiveState(); ok {
			t.Fatal("ActiveState() reported present when omitted")
		}
		if _, ok := absent.ControlGroup(); ok {
			t.Fatal("ControlGroup() reported present when omitted")
		}
		if paths, ok := absent.DropInPaths(); ok || paths != nil {
			t.Fatalf("DropInPaths() = (%v, %v), want (nil, false)", paths, ok)
		}
		if n, ok, err := absent.NRestarts(); ok || err != nil || n != 0 {
			t.Fatalf("absent NRestarts() = (%d, %v, %v), want (0, false, nil)", n, ok, err)
		}
		if span, unlimited, ok, err := absent.RestartUSec(); ok || unlimited || err != nil || span != 0 {
			t.Fatalf("absent RestartUSec() = (%v, %v, %v, %v), want (0, false, false, nil)", span, unlimited, ok, err)
		}

		emptyAndZero := ParseProperties([]byte("DropInPaths=\nNRestarts=0\nRestartUSec=0s\n"))
		if paths, ok := emptyAndZero.DropInPaths(); !ok || len(paths) != 0 {
			t.Fatalf("present empty DropInPaths() = (%v, %v), want ([], true)", paths, ok)
		}
		if n, ok, err := emptyAndZero.NRestarts(); !ok || err != nil || n != 0 {
			t.Fatalf("NRestarts=0 -> (%d, %v, %v), want (0, true, nil)", n, ok, err)
		}
		if span, unlimited, ok, err := emptyAndZero.RestartUSec(); !ok || unlimited || err != nil || span != 0 {
			t.Fatalf("RestartUSec=0s -> (%v, %v, %v, %v), want (0, false, true, nil)", span, unlimited, ok, err)
		}

		bad := ParseProperties([]byte("NRestarts=not-an-int\nRestartUSec=soon\n"))
		if _, ok, err := bad.NRestarts(); !ok || err == nil {
			t.Fatalf("bad NRestarts -> ok=%v err=%v, want (true, non-nil)", ok, err)
		}
		if _, _, ok, err := bad.RestartUSec(); !ok || err == nil {
			t.Fatalf("bad RestartUSec -> ok=%v err=%v, want (true, non-nil)", ok, err)
		}
	})

	t.Run("parse-timespan", func(t *testing.T) {
		cases := []struct {
			value string
			want  time.Duration
			bad   bool
		}{
			{"1min 30s", 90 * time.Second, false},
			{"1min 29.999000s", 89999 * time.Millisecond, false},
			{"500ms", 500 * time.Millisecond, false},
			{"2s", 2 * time.Second, false},
			{"3month", 3 * 2629800 * time.Second, false},
			{"1y", 31557600 * time.Second, false},
			{"1h 30min", 90 * time.Minute, false},
			{"1d 1h 1min 1.500000s", 90061500 * time.Millisecond, false},
			{"2w", 14 * 24 * time.Hour, false},
			{"250us", 250 * time.Microsecond, false},
			{"", 0, true},
			{"90", 0, true},
			{"3mont", 0, true},
			{"5M", 0, true},
			{"-5s", 0, true},
			{"1.2.3s", 0, true},
			{"soon", 0, true},
		}
		for _, tc := range cases {
			got, unlimited, err := ParseTimespan(tc.value)
			if tc.bad {
				if !errors.Is(err, ErrTimespan) {
					t.Fatalf("ParseTimespan(%q) err = %v, want ErrTimespan", tc.value, err)
				}
				continue
			}
			if err != nil || unlimited || got != tc.want {
				t.Fatalf("ParseTimespan(%q) = (%v, %v, %v), want (%v, false, nil)", tc.value, got, unlimited, err, tc.want)
			}
		}
		if span, unlimited, err := ParseTimespan("infinity"); err != nil || !unlimited || span != 0 {
			t.Fatalf("ParseTimespan(infinity) = (%v, %v, %v), want (0, true, nil)", span, unlimited, err)
		}
	})

	t.Run("fresh-non-cached-queries-and-actions", func(t *testing.T) {
		var calls [][]string
		responses := []string{
			"ActiveState=activating\nInvocationID=inv-1\nNRestarts=0\n",
			"ActiveState=active\nInvocationID=inv-2\nNRestarts=1\n",
		}
		prev := runSystemctl
		runSystemctl = func(_ context.Context, maxBytes int, args ...string) ([]byte, error) {
			if maxBytes != showMaxBytes {
				t.Fatalf("maxBytes = %d, want %d", maxBytes, showMaxBytes)
			}
			calls = append(calls, append([]string(nil), args...))
			if len(args) > 0 && args[0] == "show" {
				idx := len(calls) - 1
				return []byte(responses[idx]), nil
			}
			return nil, nil
		}
		t.Cleanup(func() { runSystemctl = prev })

		ctx := context.Background()
		p1, err := Show(ctx, "ze-vpp@26.12.1.service", "ActiveState", "InvocationID", "NRestarts")
		if err != nil {
			t.Fatalf("first Show: %v", err)
		}
		p2, err := Show(ctx, "ze-vpp@26.12.1.service", "ActiveState", "InvocationID", "NRestarts")
		if err != nil {
			t.Fatalf("second Show: %v", err)
		}
		if inv1, _ := p1.InvocationID(); inv1 != "inv-1" {
			t.Fatalf("first InvocationID = %q, want inv-1", inv1)
		}
		if inv2, _ := p2.InvocationID(); inv2 != "inv-2" {
			t.Fatalf("second InvocationID = %q, want inv-2 (cached read?)", inv2)
		}

		wantShowArgs := []string{"show", "--no-pager", "-p", "ActiveState", "-p", "InvocationID", "-p", "NRestarts", "ze-vpp@26.12.1.service"}
		if !reflect.DeepEqual(calls[0], wantShowArgs) || !reflect.DeepEqual(calls[1], wantShowArgs) {
			t.Fatalf("Show args = %v, want %v twice", calls, wantShowArgs)
		}

		if err := Start(ctx, "ze-vpp@26.12.1.service"); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if err := Stop(ctx, "ze-vpp@26.12.1.service"); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if err := ResetFailed(ctx, "ze-vpp@26.12.1.service"); err != nil {
			t.Fatalf("ResetFailed: %v", err)
		}
		wantActions := [][]string{
			{"start", "--no-ask-password", "ze-vpp@26.12.1.service"},
			{"stop", "--no-ask-password", "ze-vpp@26.12.1.service"},
			{"reset-failed", "--no-ask-password", "ze-vpp@26.12.1.service"},
		}
		if !reflect.DeepEqual(calls[2:], wantActions) {
			t.Fatalf("action calls = %v, want %v", calls[2:], wantActions)
		}
	})

	t.Run("invalid-unit-name-refusal", func(t *testing.T) {
		called := false
		prev := runSystemctl
		runSystemctl = func(context.Context, int, ...string) ([]byte, error) {
			called = true
			return nil, nil
		}
		t.Cleanup(func() { runSystemctl = prev })

		badUnits := []string{
			"",
			"-p",
			"--force",
			"ze vpp.service",
			"ze\nvpp.service",
			"ze\tvpp.service",
			"ze\x00vpp.service",
			"ze/vpp.service",
			`ze\vpp.service`,
			"ze;rm.service",
			"ze|cat.service",
			"ze$HOME.service",
			"ze`id`.service",
			"ze&bg.service",
		}
		ctx := context.Background()
		for _, unit := range badUnits {
			if _, err := ShowRaw(ctx, unit, "ActiveState"); err == nil {
				t.Fatalf("ShowRaw(%q) succeeded, want error", unit)
			}
			if _, err := Show(ctx, unit, "ActiveState"); err == nil {
				t.Fatalf("Show(%q) succeeded, want error", unit)
			}
			if err := Start(ctx, unit); err == nil {
				t.Fatalf("Start(%q) succeeded, want error", unit)
			}
			if err := Stop(ctx, unit); err == nil {
				t.Fatalf("Stop(%q) succeeded, want error", unit)
			}
			if err := ResetFailed(ctx, unit); err == nil {
				t.Fatalf("ResetFailed(%q) succeeded, want error", unit)
			}
		}
		if called {
			t.Fatal("invalid unit name reached systemctl runner")
		}
	})

	t.Run("bounded-output-and-errors", func(t *testing.T) {
		prevCmd := systemctlCommand
		t.Cleanup(func() { systemctlCommand = prevCmd })

		systemctlCommand = buildHelperSystemctlCmd("exact-cap")
		exact, err := ShowRaw(context.Background(), "ze-vpp@26.12.1.service", "ExecStart")
		if err != nil {
			t.Fatalf("ShowRaw exact cap failed: %v", err)
		}
		if len(exact) != showMaxBytes {
			t.Fatalf("ShowRaw len = %d, want %d", len(exact), showMaxBytes)
		}

		systemctlCommand = buildHelperSystemctlCmd("over-cap")
		over, err := ShowRaw(context.Background(), "ze-vpp@26.12.1.service", "ExecStart")
		var limitErr *OutputLimitError
		if !errors.As(err, &limitErr) || over != nil {
			t.Fatalf("ShowRaw over cap = (%v, %v), want OutputLimitError", over, err)
		}

		systemctlCommand = buildHelperSystemctlCmd("fail-stderr")
		if err := Start(context.Background(), "ze-vpp@26.12.1.service"); err == nil || !strings.Contains(err.Error(), "Failed to connect to system scope bus") {
			t.Fatalf("Start stderr error = %v, want stderr preserved", err)
		}

		systemctlCommand = buildHelperSystemctlCmd("sleep")
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := ShowRaw(ctx, "ze-vpp@26.12.1.service", "ActiveState"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("ShowRaw timeout err = %v, want DeadlineExceeded", err)
		}
	})
}
