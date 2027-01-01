package testdeployment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// receiveBufferDocker is a docker stub on a host with every kernel capability, whose
// net.core.rmem_max is $RMEM_MAX. It holds no image, and records each call.
const receiveBufferDocker = `#!/bin/sh
echo "$*" >> "$DOCKER_RECORD"
case "$*" in
*KernelVersion*) echo 7.4.0-ze ;;
*SecurityOptions*) echo '["name=seccomp,profile=builtin","name=cgroupns"]' ;;
*kernel-capabilities*) echo '{"ready": true, "capabilities": [{"subsystem": "ipsec", "kernel": "CONFIG_XFRM_USER", "state": "present"}]}' ;;
*rmem_max*) echo "$RMEM_MAX" ;;
"image inspect"*) exit 1 ;;
esac
exit 0
`

// stubReceiveBufferHost puts receiveBufferDocker on PATH and answers its record.
func stubReceiveBufferHost(t *testing.T, rmemMax string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(receiveBufferDocker), 0o755); err != nil { //nolint:gosec // a stub on a test's own PATH must be executable
		t.Fatalf("write the docker stub: %v", err)
	}
	record := filepath.Join(bin, "record")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_RECORD", record)
	t.Setenv("DOCKER_HOST", stubDaemon)
	t.Setenv("RMEM_MAX", rmemMax)
	return record
}

// VALIDATES: each tunnel scenario is refused where net.core.rmem_max is too low, with
// the value, the floor and the command that runs it in the guest. 64 MiB is enough, and
// so is a limit that a container cannot see.
// PREVENTS: a lab that runs for minutes and then shows that ze refuses VPP.
func TestReceiveBufferCheck(t *testing.T) {
	for _, scenario := range []string{VPPScenarioIPsecVPPTunnel, VPPScenarioMemoryTunnels} {
		for _, test := range []struct {
			name, rmemMax string
			want          []string
		}{
			{"too low", "4194304", []string{"4194304", "67108864",
				`./le test qemu docker-lab lab "test deployment vpp scenario ` + scenario + `" timeout 45m`}},
			{"one byte short", "67108863", []string{"67108863"}},
			{"enough", "67108864", nil},
			{"hidden", receiveBufferHidden, nil},
			{"no number", "", []string{"read net.core.rmem_max"}},
		} {
			t.Run(scenario+"/"+test.name, func(t *testing.T) {
				stubReceiveBufferHost(t, test.rmemMax)
				v := newVPP(t.TempDir())
				v.ctx, v.Progress = t.Context(), nil
				err := v.checkReceiveBuffer([]vppEvidenceRunStep{{name: VPPScenarioFirewall}, {name: scenario}})
				if len(test.want) == 0 {
					if err != nil {
						t.Fatalf("the host is refused: %v", err)
					}
					return
				}
				if err == nil {
					t.Fatal("the host is accepted")
				}
				for _, want := range test.want {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal does not hold %q: %v", want, err)
					}
				}
			})
		}
	}
}

// VALIDATES: a run without a tunnel scenario never asks for net.core.rmem_max.
// PREVENTS: the default scenarios refused on a host on which they work.
func TestReceiveBufferIsAskedForTunnelsOnly(t *testing.T) {
	record := stubReceiveBufferHost(t, "1")
	v := newVPP(t.TempDir())
	v.ctx = t.Context()
	steps := append(v.scenarioRuns(), vppEvidenceRunStep{name: VPPScenarioMemoryNoReadlink})
	if err := v.checkReceiveBuffer(steps); err != nil {
		t.Errorf("the host is refused: %v", err)
	}
	if recorded, err := os.ReadFile(record); err == nil { //nolint:gosec // the test's own temporary file
		t.Errorf("docker was called: %s", recorded)
	}
}

// VALIDATES: a run of ipsec-vpp-tunnel stops at net.core.rmem_max after the kernel
// check, and before it looks for an image or starts a container of the lab.
// PREVENTS: the check in code that no run reaches.
func TestTunnelRunStopsAtTheReceiveBuffer(t *testing.T) {
	record := stubReceiveBufferHost(t, "4194304")
	t.Setenv("NO_BUILD", "1")
	run := newVPP(t.TempDir())
	run.Progress, run.Scenarios = nil, []string{VPPScenarioIPsecVPPTunnel}
	daemon := filepath.Join(run.Tree, daemonRel(run.Goarch))
	if err := os.MkdirAll(filepath.Dir(daemon), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(daemon, []byte("stand-in"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := run.Run(t.Context())
	if err == nil {
		t.Fatal("the run went on")
	}
	if !strings.Contains(err.Error(), "net.core.rmem_max of the Docker host is 4194304") {
		t.Errorf("the run stopped for another reason: %v", err)
	}
	recorded, err := os.ReadFile(record) //nolint:gosec // the test's own temporary file
	if err != nil {
		t.Fatal(err)
	}
	kernel, buffer, found := strings.Cut(string(recorded), "kernel-capabilities")
	if !found {
		t.Fatalf("the kernel was not checked:\n%s", recorded)
	}
	if strings.Contains(kernel, "rmem_max") {
		t.Errorf("net.core.rmem_max was read before the kernel check:\n%s", recorded)
	}
	for line := range strings.Lines(buffer) {
		if strings.HasPrefix(line, "image inspect ") || strings.HasPrefix(line, "pull ") || strings.HasPrefix(line, "run -d") {
			t.Errorf("the run went on after the refusal: %s", line)
		}
	}
}
