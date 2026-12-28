// Design: docs/architecture/testing/runner-architecture.md -- the fleet-hub server kind.
package cli

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/labconfig"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	fleetFakeHealthy  = `{"data":[{"name":"edge-01","connected":true,"reported":true}]}`
	fleetFakeSilent   = `{"data":[{"name":"edge-01","connected":true,"reported":false}]}`
	fleetFakeOffline  = `{"name":"edge-01","connected":false}`
	fleetFakeHubEnv   = "ZE_TEST_FLEET_HUB_MARK"
	fleetFakeRunsOn   = "exec sleep 60"
	fleetFakeExits    = "exit 3"
	fleetHubPIDFile   = "server.pid"
	fleetHubArgsFile  = "hub.args"
	fleetHubDirFile   = "hub.dir"
	fleetHubMarkFile  = "hub.mark"
	fleetDevicePID    = "device.pid"
	fleetDeviceMark   = "device.mark"
	fleetHubLogLine   = "the hub said this"
	fleetDeviceLogged = "the device said this"
)

func fleetFakeApplied() string {
	return `{"name":"edge-01","connected":true,"ack-result":"applied","ack-version":"` +
		fleet.VersionHash(labconfig.FleetDeviceServed()) + `"}`
}

// installFakeFleetZe writes a ze that answers the two fleet questions with
// device and health, serves the owned TLS fixture as the hub, and ends the
// device's process with deviceRun. Each daemon records its process id.
func installFakeFleetZe(t *testing.T, dir, device, health, deviceRun string) string {
	t.Helper()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(control.Close)
	hub := installWebOwnedExecutables(t, dir, control.URL, "fleet-hub", false).ze
	in := func(name string) string { return strconv.Quote(filepath.Join(dir, name)) }
	script := `#!/bin/bash
case "$1" in
init|data) exit 0 ;;
cli)
	case "$3" in
	*health*) echo '` + health + `' ;;
	*) echo '` + device + `' ;;
	esac
	exit 0 ;;
esac
if [ "$2" = "--web" ]; then
	echo "` + fleetHubLogLine + `"
	echo "$*" >` + in(fleetHubArgsFile) + `
	pwd >` + in(fleetHubDirFile) + `
	printf '%s' "$` + fleetFakeHubEnv + `" >` + in(fleetHubMarkFile) + `
	exec ` + strconv.Quote(hub) + ` "$@"
fi
echo "` + fleetDeviceLogged + `"
echo $$ >` + in(fleetDevicePID) + `
printf '%s' "$` + fleetFakeHubEnv + `" >` + in(fleetDeviceMark+".part") + `
mv ` + in(fleetDeviceMark+".part") + " " + in(fleetDeviceMark) + `
` + deviceRun + "\n"
	path := filepath.Join(dir, "ze")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFleetFake(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(body))
}

// requireFleetFakeGone fails while a daemon of the start still runs, or its
// directory still exists.
func requireFleetFakeGone(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{fleetHubPIDFile, fleetDevicePID} {
		pid, err := strconv.Atoi(readFleetFake(t, dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("%s: process %d was not reaped: %v", name, pid, err)
		}
	}
	base := filepath.Dir(readFleetFake(t, dir, fleetHubDirFile))
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the directory %s was kept: %v", base, err)
	}
}

func startFakeFleet(ctx context.Context, t *testing.T, ze string, env []webtesting.WBEnvVar, users []webtesting.WBAuthUser) (*zeTestWebServer, error) {
	t.Helper()
	reservation, _, err := runner.ReservePorts(webPortBase, fleetHubPorts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reservation.Release)
	port := reservation.Start
	return zeTestStartFleetHubServer(ctx, ze, "127.0.0.1:"+textbuf.StringInt(int64(port)),
		labconfig.FleetHubPorts{SSH: port + 1, Plugin: port + 2, Managed: port + 3}, env, users)
}

// TestWebFleetHubOwnsBothDaemons starts the pair over a fake ze, whose answers
// are the ones a hub with a settled device gives.
//
// VALIDATES: a start returns two running daemons, option=env reaches the hub
// alone, option=auth removes --insecure-web, and stop reaps both and removes
// their directory.
// PREVENTS: a device that outlives its browser case.
func TestWebFleetHubOwnsBothDaemons(t *testing.T) {
	reader := []webtesting.WBAuthUser{{Name: "noc", Password: "reader-fixture", Role: "read-only"}}
	for name, users := range map[string][]webtesting.WBAuthUser{"open": nil, "auth": reader} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ze := installFakeFleetZe(t, dir, fleetFakeApplied(), fleetFakeHealthy, fleetFakeRunsOn)
			srv, err := startFakeFleet(context.Background(), t, ze, []webtesting.WBEnvVar{{Var: fleetFakeHubEnv, Value: "marked"}}, users)
			if err != nil {
				t.Fatal(err)
			}
			if srv.cmd == nil || srv.aux == nil {
				t.Error("the start published fewer than two daemons")
			}
			// The fake hub answers for the device at once, so the start can end
			// before the device wrote its files.
			written := func() bool {
				_, err := os.Stat(filepath.Join(dir, fleetDeviceMark))
				return err == nil
			}
			wrote := assert.Eventually(t, written, 30*time.Second, 10*time.Millisecond, "the device never ran")
			if err := srv.stop(); err != nil {
				t.Fatal(err)
			}
			if !wrote {
				return
			}
			insecure := strings.Contains(readFleetFake(t, dir, fleetHubArgsFile), "--insecure-web")
			if want := len(users) == 0; insecure != want {
				t.Errorf("the hub ran with --insecure-web: %t, want %t", insecure, want)
			}
			if got := readFleetFake(t, dir, fleetHubMarkFile); got != "marked" {
				t.Errorf("the hub's environment holds %q, want marked", got)
			}
			if mark := readFleetFake(t, dir, fleetDeviceMark); mark != "" {
				t.Errorf("option=env reached the device: %q", mark)
			}
			requireFleetFakeGone(t, dir)
		})
	}
}

// TestWebFleetHubDeviceExitFailsTheStart ends the device before it connects, and
// after it applied its configuration but before it reported its health.
//
// VALIDATES: the start fails without waiting out its bound, names the exit, and
// carries what both daemons wrote; neither daemon nor the directory is left.
// PREVENTS: a failed start that leaks the hub, or that says only "timeout".
func TestWebFleetHubDeviceExitFailsTheStart(t *testing.T) {
	for name, tc := range map[string]struct{ device, health, waited, answer string }{
		"before it connects": {fleetFakeOffline, fleetFakeHealthy, "the configuration the hub serves", "edge-01 is not connected"},
		"before its health":  {fleetFakeApplied(), fleetFakeSilent, "the device's health report", "edge-01 has reported no health"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ze := installFakeFleetZe(t, dir, tc.device, tc.health, fleetFakeExits)
			srv, err := startFakeFleet(context.Background(), t, ze, nil, nil)
			if srv != nil {
				t.Fatal(errors.Join(errors.New("a failed start published a server"), srv.stop()))
			}
			if err == nil {
				t.Fatal("the start passed with no device")
			}
			for _, want := range []string{"the managed device exited", tc.waited, tc.answer, fleetHubLogLine, fleetDeviceLogged} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the failure does not say %q:\n%v", want, err)
				}
			}
			requireFleetFakeGone(t, dir)
		})
	}
}

// TestWebFleetHubBudgetIsNotAnExit ends the case while the device never
// connects. The end of the case kills both daemons and the running question.
//
// VALIDATES: the failure names the budget that ran out, at whichever step.
// PREVENTS: a report of a daemon that crashed, when the case killed it.
func TestWebFleetHubBudgetIsNotAnExit(t *testing.T) {
	budget := errors.New("the budget of the case ran out")
	ctx, cancel := context.WithTimeoutCause(context.Background(), 3*time.Second, budget)
	defer cancel()
	ze := installFakeFleetZe(t, t.TempDir(), fleetFakeOffline, fleetFakeHealthy, fleetFakeRunsOn)
	srv, err := startFakeFleet(ctx, t, ze, nil, nil)
	if srv != nil {
		t.Fatal(errors.Join(errors.New("a failed start published a server"), srv.stop()))
	}
	if !errors.Is(err, budget) {
		t.Fatalf("the failure does not name the budget: %v", err)
	}
	if strings.Contains(err.Error(), "exited while") {
		t.Errorf("the failure reports an exit the case caused: %v", err)
	}
}

// TestWebFleetHubCanceledStart checks that a canceled case starts nothing.
func TestWebFleetHubCanceledStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	srv, err := zeTestStartFleetHubServer(ctx, "/no-such-owned-server", "127.0.0.1:1", labconfig.FleetHubPorts{SSH: 2, Plugin: 3, Managed: 4}, nil, nil)
	if srv != nil {
		t.Fatal("a canceled start published a server")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled start answered %v", err)
	}
}

// TestWebFleetHubHealthNeedsOneReportedRow runs the health question against
// each answer that is not a reported, connected edge-01.
//
// VALIDATES: only `reported` true on the one connected row ends the wait.
// PREVENTS: a browser case that starts on a row the hub filled with defaults.
func TestWebFleetHubHealthNeedsOneReportedRow(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"reported", fleetFakeHealthy, ""},
		{"silent", fleetFakeSilent, "reported no health"},
		{"offline", `{"data":[{"name":"edge-01","connected":false,"reported":true}]}`, "not connected"},
		{"empty", `{"data":[]}`, "answered 0 rows"},
		{"other", `{"data":[{"name":"edge-02","connected":true,"reported":true}]}`, `"edge-02"`},
		{"no-json", `error: no such command`, "invalid character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			start := &fleetHubStart{zeBin: installFakeFleetZe(t, dir, fleetFakeOffline, tc.answer, fleetFakeExits), hubDir: dir, operator: os.Environ()}
			requireFleetVerdict(t, start.healthReported(context.Background()), tc.want)
		})
	}
}

// TestWebFleetDeviceApplied checks each state in which the device does not run
// the configuration the hub serves.
func TestWebFleetDeviceApplied(t *testing.T) {
	settled := fleetDeviceState{Name: "edge-01", Connected: true, AckResult: "applied", AckVersion: "v2"}
	offline, refused, older := settled, settled, settled
	offline.Connected = false
	refused.AckResult = "rejected"
	older.AckVersion = "v1"
	requireFleetVerdict(t, settled.applied("v2"), "")
	requireFleetVerdict(t, offline.applied("v2"), "not connected")
	requireFleetVerdict(t, refused.applied("v2"), `"rejected"`)
	requireFleetVerdict(t, older.applied("v2"), "applied version v1")
}

// requireFleetVerdict checks that err is nil for an empty want, and says want
// otherwise.
func requireFleetVerdict(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("a settled device was refused: %v", err)
		}
		return
	}
	if err == nil {
		t.Errorf("no refusal, want one that says %q", want)
		return
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("refusal %q does not say %q", err, want)
	}
}

// TestServerTailKeepsTheEnd checks the bound of a daemon's kept output.
//
// VALIDATES: a short output is whole, and a long one ends with its last line,
// starts at a line start, and stays under the bound.
// PREVENTS: a failure report that shows the start of a log, or half a line.
func TestServerTailKeepsTheEnd(t *testing.T) {
	var short, long serverTail
	if _, err := short.Write([]byte("one line\n")); err != nil {
		t.Fatal(err)
	}
	if got := short.String(); got != "one line\n" {
		t.Errorf("short tail = %q", got)
	}
	for index := range 4000 {
		if _, err := long.Write([]byte("line " + textbuf.StringInt(int64(index)) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	got := long.String()
	if len(got) > serverTailMax {
		t.Errorf("tail holds %d octets, the bound is %d", len(got), serverTailMax)
	}
	if !strings.HasPrefix(got, "line ") {
		t.Errorf("tail starts inside a line: %q", got[:20])
	}
	if !strings.HasSuffix(got, "\nline 3999\n") {
		t.Errorf("tail lost the last line: %q", got[len(got)-20:])
	}
}
