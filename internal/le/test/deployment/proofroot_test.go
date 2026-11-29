// Related: daemonkernel_test.go -- the docker stub and daemon stand-in these tests reuse.

package testdeployment

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// refusingDocker is a docker on PATH whose kernel probe passes, that holds
// every image, and that refuses every detached start after creating the
// container: the vhost-net refusal vpp met on 2026-10-19, which left
// `ze-vpp-evidence-2578373` in Created state. A removal prints the name, as
// docker does for a container it removed.
const refusingDocker = `#!/bin/sh
echo "$*" >> "$DOCKER_RECORD"
case "$*" in
*KernelVersion*) echo 6.8.0-117-generic ;;
*SecurityOptions*) echo '["name=seccomp,profile=builtin","name=cgroupns"]' ;;
*kernel-capabilities*) echo '{"ready": true, "capabilities": [{"subsystem": "l2tp", "kernel": "CONFIG_L2TP", "state": "present"}]}' ;;
"start "*)
  echo 'docker: Error response from daemon: error gathering device information while adding custom device "/dev/vhost-net": no such file or directory' >&2
  exit 125 ;;
"rm -f "*) for last; do :; done; echo "$last" ;;
esac
exit 0
`

// stageProofDocker puts script on PATH as docker, plants the stand-in daemon
// NO_BUILD reuses for goarch, and answers the tree and the docker record.
func stageProofDocker(t *testing.T, script, goarch, tree string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil { //nolint:gosec // a stub on a test's own PATH must be executable
		t.Fatalf("write the docker stub: %v", err)
	}
	record := filepath.Join(bin, "record")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_RECORD", record)
	t.Setenv("DOCKER_HOST", stubDaemon)
	t.Setenv("NO_BUILD", "1")

	daemon := filepath.Join(tree, daemonRel(goarch))
	if err := os.MkdirAll(filepath.Dir(daemon), 0o750); err != nil {
		t.Fatalf("make the daemon directory: %v", err)
	}
	if err := os.WriteFile(daemon, []byte("stand-in"), 0o600); err != nil {
		t.Fatalf("write the stand-in daemon: %v", err)
	}
	return record
}

// rootedProof is one signal-rooted deployment proof and the run it performs
// under a context.
type rootedProof struct {
	name   string
	goarch func(tree string) string
	run    func(ctx context.Context, tree string) error
}

// rootedProofs answers the container proofs a deployment verb roots on
// signals (signalRooted in actions.go).
func rootedProofs() []rootedProof {
	return []rootedProof{
		{"l2tp", func(tree string) string { return NewL2TP(tree).Goarch }, func(ctx context.Context, tree string) error {
			_, err := NewL2TP(tree).Run(ctx)
			return err
		}},
		{"vpp", func(tree string) string { return newVPP(tree).Goarch }, func(ctx context.Context, tree string) error {
			_, err := newVPP(tree).Run(ctx)
			return err
		}},
		{"vpp-iface", func(tree string) string { return newVPPIface(tree).Goarch }, func(ctx context.Context, tree string) error {
			_, err := newVPPIface(tree).Run(ctx)
			return err
		}},
	}
}

// VALIDATES: the kernel probe of each signal-rooted proof runs under the
// verb's root, so the root ending (a Ctrl-C) ends the probe before it starts.
// METHOD: each proof runs under a canceled root with a docker stub that
// records every command it is handed. A probe rooted on context.Background
// runs the stub; one under the root never starts it.
// PREVENTS: a Ctrl-C the docker client never sees, because it heads a
// process group of its own, leaving the probe to run to its bound.
func TestRootedProofsProbeTheKernelUnderTheVerbRoot(t *testing.T) {
	for _, proof := range rootedProofs() {
		t.Run(proof.name, func(t *testing.T) {
			tree := t.TempDir()
			record := stageProofDocker(t, proofDocker, proof.goarch(tree), tree)
			canceled, cancel := context.WithCancel(t.Context())
			cancel()

			if err := proof.run(canceled, tree); err == nil {
				t.Fatalf("%s under a canceled root answered no error", proof.name)
			}
			if recorded, readErr := os.ReadFile(record); readErr == nil { //nolint:gosec // the test's own temp file
				t.Fatalf("%s ran docker under a canceled root:\n%s", proof.name, recorded)
			}
		})
	}
}

// recordingGo is a go on PATH that records each invocation and builds nothing.
const recordingGo = `#!/bin/sh
echo "$*" >> "$GO_RECORD"
exit 0
`

// VALIDATES: the daemon build of each signal-rooted proof runs under the
// verb's root, so the SIGTERM that ends the verb ends a cold cross-compile
// rather than leaving it to run to buildTimeout.
// METHOD: NO_BUILD is unset, so each proof builds; a go stub on PATH records
// every invocation, and the tree carries the real feature-gates.txt so the
// build reaches exec. Under a canceled root a build rooted on the verb never
// starts the stub; one rooted on context.Background runs it.
// PREVENTS: runDaemonBuild taking context.Background again, which a SIGTERM
// to le (or `./le job run`, which signals the le pid only) cannot reach.
func TestRootedProofsBuildTheDaemonUnderTheVerbRoot(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find the checkout: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(root, "feature-gates.txt")) //nolint:gosec // the checkout's own manifest
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	for _, proof := range rootedProofs() {
		t.Run(proof.name, func(t *testing.T) {
			tree := t.TempDir()
			stageProofDocker(t, proofDocker, proof.goarch(tree), tree)
			t.Setenv("NO_BUILD", "")
			if err := os.WriteFile(filepath.Join(tree, "feature-gates.txt"), manifest, 0o600); err != nil {
				t.Fatalf("write the feature manifest: %v", err)
			}
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "go"), []byte(recordingGo), 0o755); err != nil { //nolint:gosec // a stub on a test's own PATH must be executable
				t.Fatalf("write the go stub: %v", err)
			}
			record := filepath.Join(bin, "record")
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("GO_RECORD", record)
			canceled, cancel := context.WithCancel(t.Context())
			cancel()

			if err := proof.run(canceled, tree); err == nil {
				t.Fatalf("%s under a canceled root answered no error", proof.name)
			}
			if recorded, readErr := os.ReadFile(record); readErr == nil { //nolint:gosec // the test's own temp file
				t.Fatalf("%s ran go under a canceled root:\n%s", proof.name, recorded)
			}
		})
	}
}

// VALIDATES: G-2 through each proof's own Run: a detached start docker
// issued and refused, after the daemon created the container, is still
// followed by the proof's removal of that container.
// METHOD: the stub passes the kernel probe, holds every image, creates the
// container and refuses its `docker start` with exit 125; the record must show
// the create, then the refused start of the created name, then an `rm -f` of
// that name. The VPP proofs boot a pulled image here: their patched default is
// served from the image cache, whose key reads a build context a bare test
// tree lacks, so they would refuse before any docker command.
// PREVENTS: a proof that defers its removal only after a successful start
// (the `if err != nil { return }` above the defer), which
// TestFailedProofStartStillRemovesItsContainer, driving startProofContainer
// alone, cannot see.
func TestRefusedProofStartRemovesItsContainer(t *testing.T) {
	// env.Get caches os.Environ() on first read, so the registered key is set
	// through env.Set rather than t.Setenv alone.
	prevImage := env.Get(VPPImageKey)
	if err := env.Set(VPPImageKey, "ligato/vpp-base:26.06-release"); err != nil {
		t.Fatalf("set %s: %v", VPPImageKey, err)
	}
	t.Cleanup(func() {
		if err := env.Set(VPPImageKey, prevImage); err != nil {
			t.Errorf("restore %s: %v", VPPImageKey, err)
		}
	})
	for _, proof := range rootedProofs() {
		t.Run(proof.name, func(t *testing.T) {
			tree := t.TempDir()
			record := stageProofDocker(t, refusingDocker, proof.goarch(tree), tree)

			runErr := proof.run(t.Context(), tree)
			if runErr == nil {
				t.Fatalf("%s answered no error for a refused start", proof.name)
			}
			recorded, err := os.ReadFile(record) //nolint:gosec // the test's own temp file
			if err != nil {
				t.Fatalf("%s ran no docker command (%v); read the docker record: %v", proof.name, runErr, err)
			}
			created := ""
			refused := false
			removed := false
			for line := range strings.SplitSeq(string(recorded), "\n") {
				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}
				switch {
				case fields[0] == "create":
					created = line
				case created != "" && fields[0] == "start" && strings.Contains(created, "--name "+fields[1]+" "):
					refused = true
				case refused && fields[0] == "rm" && strings.Contains(created, fields[len(fields)-1]):
					removed = true
				}
			}
			if created == "" {
				t.Fatalf("%s never issued a detached create (%v):\n%s", proof.name, runErr, recorded)
			}
			if !refused {
				t.Fatalf("%s never issued the start the stub refuses for its created container (%v):\n%s", proof.name, runErr, recorded)
			}
			if !removed {
				t.Fatalf("%s left the container of its refused start in place:\n%s", proof.name, recorded)
			}
		})
	}
}
