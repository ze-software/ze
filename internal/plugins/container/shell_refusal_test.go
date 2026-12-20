// Design: docs/architecture/container/runtime.md -- container shell pre-open refusals, command splitting, and config validation

package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestShellRefusesTraceCapableContainer validates O-7 under entry design A1:
// containers granting CAP_SYS_PTRACE or all capabilities are refused with a
// message naming the capability, the A1 rationale, and the config leaf to
// remove, while capability-drop: all remains allowed.
func TestShellRefusesTraceCapableContainer(t *testing.T) {
	cases := []struct {
		name      string
		caps      []string
		dropAll   bool
		wantErr   bool
		wantToken string
	}{
		{name: "ptrace", caps: []string{"CAP_SYS_PTRACE"}, wantErr: true, wantToken: "CAP_SYS_PTRACE"},
		{name: "all", caps: []string{"all"}, wantErr: true, wantToken: "all"},
		{name: "drop-all-only", dropAll: true, wantErr: false},
		{name: "default-caps", wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sup := setupRunningContainerForShell(t, tc.name)
			sup.mu.Lock()
			inst := sup.desired[tc.name]
			inst.capabilities = tc.caps
			inst.capabilityDropAll = tc.dropAll
			sup.desired[tc.name] = inst
			sup.mu.Unlock()

			_, err := checkShellPreconditions(sup, tc.name, "", false)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected refusal for %s", tc.name)
				}
				msg := err.Error()
				if !strings.Contains(msg, tc.wantToken) {
					t.Errorf("error %q does not name capability %q", msg, tc.wantToken)
				}
				if !strings.Contains(msg, "A1") {
					t.Errorf("error %q does not explain A1 trace risk", msg)
				}
				if !strings.Contains(msg, "delete container instance "+tc.name+" capability") {
					t.Errorf("error %q does not name capability removal leaf", msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected refusal: %v", err)
			}
		})
	}
}

// TestShellRefusesNonRunningStates validates AC-16: unknown, disabled,
// waiting-image, stopped, failed, and restarting containers are refused with
// their state and fix command.
func TestShellRefusesNonRunningStates(t *testing.T) {
	lib := &fakeLibrary{events: &eventLog{}}
	store := &fakeStore{}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	t.Cleanup(sup.close)

	cfg := containerConfig{
		instances: []instanceConfig{
			{name: "off", image: "redis:7", enabled: false},
			{name: "waiter", image: "nginx:1", enabled: true},
			{name: "down", image: "busybox:1", enabled: true},
			{name: "broken", image: "busybox:1", enabled: true},
			{name: "bouncing", image: "busybox:1", enabled: true},
		},
		shell: defaultShellConfig(),
	}
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install: %v", err)
	}
	sup.mu.Lock()
	sup.states["waiter"] = StateWaitingImage
	sup.waiting["waiter"] = Absent{Reference: "docker.io/library/nginx:1", Reason: AbsentNeverFetched}
	sup.states["down"] = StateStopped
	sup.states["broken"] = StateFailed
	sup.states["bouncing"] = StateRestarting
	sup.mu.Unlock()

	cases := []struct {
		name    string
		wantFix string
	}{
		{name: "missing", wantFix: "ze show container list"},
		{name: "off", wantFix: "set container instance off enabled true"},
		{name: "waiter", wantFix: "ze create container image reference docker.io/library/nginx:1"},
		{name: "down", wantFix: "ze request container restart name down"},
		{name: "broken", wantFix: "ze request container restart name broken"},
		{name: "bouncing", wantFix: "ze request container restart name bouncing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := checkShellPreconditions(sup, tc.name, "", false)
			if err == nil {
				t.Fatalf("expected refusal for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantFix) {
				t.Errorf("error %q does not contain fix %q", err.Error(), tc.wantFix)
			}
		})
	}
}

// TestShellRefusesMissingProgram validates AC-15: missing /bin/sh, missing
// explicit command, non-executable file, and escaping symlinks are refused
// before any session is created, while a valid executable succeeds.
func TestShellRefusesMissingProgram(t *testing.T) {
	rootfs := t.TempDir()
	binDir := filepath.Join(rootfs, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	appPath := filepath.Join(binDir, "app")
	if err := os.WriteFile(appPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write app: %v", err)
	}
	noExecPath := filepath.Join(binDir, "noexec")
	if err := os.WriteFile(noExecPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("write noexec: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "escape")
	if err := os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(binDir, "escape")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}

	sup := setupRunningContainerForShell(t, "web")
	sup.mu.Lock()
	sup.running["web"].rootfs = rootfs
	sup.mu.Unlock()

	for _, cmd := range []string{"", "/bin/missing", "missing", "/bin/noexec", "/bin/escape"} {
		_, err := checkShellPreconditions(sup, "web", cmd, false)
		if err == nil {
			t.Errorf("expected refusal for command %q", cmd)
			continue
		}
		if !strings.Contains(err.Error(), "ze request container shell name web command PROGRAM") {
			t.Errorf("command %q error %q missing fix", cmd, err.Error())
		}
	}
	if len(sup.sessions.list()) != 0 {
		t.Fatalf("refused program opens created sessions: %+v", sup.sessions.list())
	}

	// Absolute and PATH-resolved valid executables succeed.
	if _, err := checkShellPreconditions(sup, "web", "/bin/app", false); err != nil {
		t.Fatalf("expected /bin/app to succeed: %v", err)
	}
	if _, err := checkShellPreconditions(sup, "web", "app", false); err != nil {
		t.Fatalf("expected PATH lookup of app to succeed: %v", err)
	}
}

// TestShellRefusesMissingPTSOnlyForTTY validates AC-17: missing devpts mount
// or missing /dev/pts directory refuses terminal requests while allowing the
// non-terminal form.
func TestShellRefusesMissingPTSOnlyForTTY(t *testing.T) {
	rootfs := t.TempDir()
	binDir := filepath.Join(rootfs, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "app"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write app: %v", err)
	}

	sup := setupRunningContainerForShell(t, "web")
	sup.mu.Lock()
	sup.running["web"].rootfs = rootfs
	sup.running["web"].hasPTSMount = false
	sup.mu.Unlock()

	if _, err := checkShellPreconditions(sup, "web", "/bin/app", true); err == nil {
		t.Fatal("expected TTY refusal when hasPTSMount is false")
	} else if !strings.Contains(err.Error(), "/dev/pts") || !strings.Contains(err.Error(), "non-terminal") {
		t.Errorf("unexpected pts refusal message: %q", err.Error())
	}
	if _, err := checkShellPreconditions(sup, "web", "/bin/app", false); err != nil {
		t.Fatalf("expected non-TTY form to succeed without pts mount: %v", err)
	}

	// Mount enabled, but /dev/pts directory missing inside rootfs.
	sup.mu.Lock()
	sup.running["web"].hasPTSMount = true
	sup.mu.Unlock()
	if _, err := checkShellPreconditions(sup, "web", "/bin/app", true); err == nil {
		t.Fatal("expected TTY refusal when /dev/pts directory is absent")
	}
	if err := os.MkdirAll(filepath.Join(rootfs, "dev", "pts"), 0o755); err != nil {
		t.Fatalf("mkdir dev/pts: %v", err)
	}
	if _, err := checkShellPreconditions(sup, "web", "/bin/app", true); err != nil {
		t.Fatalf("expected TTY to succeed when /dev/pts exists: %v", err)
	}
}

// TestShellCommandWordSplitting validates O-3: command uses Ze's quoted-word
// grammar and passes unquoted '|' as a literal word with no host shell.
func TestShellCommandWordSplitting(t *testing.T) {
	got, err := splitShellCommand(`ls -l "my dir" | wc`)
	if err != nil {
		t.Fatalf("splitShellCommand: %v", err)
	}
	want := []string{"ls", "-l", "my dir", "|", "wc"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	escaped, err := splitShellCommand(`echo "a\"b\nc"`)
	if err != nil {
		t.Fatalf("splitShellCommand escaped: %v", err)
	}
	if !slices.Equal(escaped, []string{"echo", "a\"b\nc"}) {
		t.Fatalf("escaped got %v", escaped)
	}
	for _, bad := range []string{"", "   ", `echo "unterminated`, `ls \tmp`} {
		if _, badErr := splitShellCommand(bad); badErr == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

// TestShellConfigBoundsAndValidation validates defaults, inclusive ranges, and
// idle-timeout <= absolute-timeout refusal for container shell config.
func TestShellConfigBoundsAndValidation(t *testing.T) {
	parse := func(shellJSON string) (containerConfig, error) {
		data := `{"container":{`
		if shellJSON != "" {
			data += `"shell":` + shellJSON
		}
		data += `}}`
		return parseContainerConfig(data)
	}

	def, err := parse("")
	if err != nil {
		t.Fatalf("default parse: %v", err)
	}
	if def.shell.idleTimeout != 900*time.Second || def.shell.absoluteTimeout != 28800*time.Second || def.shell.sessionLimit != 4 {
		t.Fatalf("unexpected defaults: %+v", def.shell)
	}

	minCfg, err := parse(`{"idle-timeout":30,"absolute-timeout":60,"session-limit":1}`)
	if err != nil {
		t.Fatalf("min bounds parse: %v", err)
	}
	if minCfg.shell.idleTimeout != 30*time.Second || minCfg.shell.absoluteTimeout != 60*time.Second || minCfg.shell.sessionLimit != 1 {
		t.Fatalf("unexpected min bounds: %+v", minCfg.shell)
	}

	maxCfg, err := parse(`{"idle-timeout":86400,"absolute-timeout":86400,"session-limit":16}`)
	if err != nil {
		t.Fatalf("max bounds parse: %v", err)
	}
	if maxCfg.shell.idleTimeout != 86400*time.Second || maxCfg.shell.absoluteTimeout != 86400*time.Second || maxCfg.shell.sessionLimit != 16 {
		t.Fatalf("unexpected max bounds: %+v", maxCfg.shell)
	}

	invalid := []string{
		`{"idle-timeout":29}`,
		`{"idle-timeout":86401}`,
		`{"absolute-timeout":59}`,
		`{"absolute-timeout":86401}`,
		`{"session-limit":0}`,
		`{"session-limit":17}`,
		`{"idle-timeout":120,"absolute-timeout":60}`,
		`"not-an-object"`,
	}
	for _, raw := range invalid {
		if _, badErr := parse(raw); badErr == nil {
			t.Errorf("expected refusal for shell config %s", raw)
		}
	}

	// Ensure parseContainerSections wires through the same shell validation.
	_, present, err := parseContainerSections([]sdk.ConfigSection{{
		Root: configRoot,
		Data: `{"container":{"shell":{"idle-timeout":100,"absolute-timeout":60}}}`,
	}})
	if !present || err == nil {
		t.Fatalf("parseContainerSections: present=%v err=%v, want refusal", present, err)
	}
}

// TestShellRefusesBareOneShotSurfaces validates R-10: invoking request
// container shell without command or input on a one-shot surface (web, REST,
// MCP) fails closed naming the command leaf and live terminal surfaces, while
// SSH without a terminal remains allowed for piped /bin/sh (AC-3).
func TestShellRefusesBareOneShotSurfaces(t *testing.T) {
	for _, surface := range []string{audit.Web, audit.REST, audit.MCP} {
		t.Run("refuses-"+surface, func(t *testing.T) {
			sup := setupRunningContainerForShell(t, "web")
			launcher := &fakeShellLauncher{}
			sess := newFakeShellSessionBridge()
			_, err := handleShellOpen(t.Context(), sup, launcher, sess, sdk.InteractiveRequest{
				SessionID: "bare-" + surface,
				Command:   cmdRequestShell,
				Args:      []string{"web"},
				Caller:    "admin",
				Surface:   surface,
			})
			if err == nil {
				t.Fatalf("expected bare refusal on surface %s", surface)
			}
			msg := err.Error()
			for _, want := range []string{"command", "SSH", "ze cli", "gRPC Session"} {
				if !strings.Contains(msg, want) {
					t.Errorf("surface %s error %q missing %q", surface, msg, want)
				}
			}
			if len(launcher.procs) != 0 {
				t.Fatalf("launcher started %d times on refused bare call", len(launcher.procs))
			}
		})
	}

	t.Run("allows-ssh-piped-default-shell", func(t *testing.T) {
		sup := setupRunningContainerForShell(t, "web")
		launcher := &fakeShellLauncher{}
		sess := newFakeShellSessionBridge()
		_, err := handleShellOpen(t.Context(), sup, launcher, sess, sdk.InteractiveRequest{
			SessionID: "ssh-piped",
			Command:   cmdRequestShell,
			Args:      []string{"web"},
			Caller:    "admin",
			Surface:   audit.SSH,
		})
		if err != nil {
			t.Fatalf("unexpected SSH piped refusal: %v", err)
		}
		if len(launcher.procs) != 1 {
			t.Fatalf("launcher started %d times, want 1", len(launcher.procs))
		}
		zero := 0
		launcher.procs[0].exitCh <- shellExitResult{exitStatus: &zero, reason: shellEndReasonExited}
		<-sess.exitCh
	})
}
