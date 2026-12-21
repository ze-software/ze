package siteterminaldemo

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// kernelLackingDocker is a docker on PATH whose daemon kernel lacks MOBIKE's
// XFRM_MSG_MIGRATE_STATE. It records every argv and answers the kernel probe
// with one absent row.
const kernelLackingDocker = `#!/bin/sh
echo "$*" >> "$DOCKER_RECORD"
case "$*" in
*KernelVersion*) echo 6.8.0-117-generic ;;
*SecurityOptions*) echo '["name=seccomp,profile=builtin","name=cgroupns"]' ;;
*kernel-capabilities*)
  echo '{"ready": false, "capabilities": [{"subsystem": "ipsec-mobike", "kernel": "CONFIG_XFRM_MIGRATE", "state": "absent", "reason": "XFRM_MSG_MIGRATE_STATE: invalid argument"}]}'
  exit 1 ;;
esac
exit 0
`

// VALIDATES: AC-3 through the terminal-demo render and the renderer's validate
// mode, with the production check (no KernelCheck option). A daemon kernel
// lacking an enrolled feature refuses the render or the validation, naming the feature and the kernel release, before any validator
// or recorder container starts.
// PREVENTS: a demo recorded on a kernel Ze does not support, whose transcript
// then shows a host fact as product behavior.
func TestRenderRefusesMissingKernelFeature(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(kernelLackingDocker), 0o755); err != nil { //nolint:gosec // a stub on a test's own PATH must be executable
		t.Fatalf("write the docker stub: %v", err)
	}
	record := filepath.Join(bin, "record")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_RECORD", record)
	// The docker stub dials no daemon. Naming one keeps the verdict off the
	// host: on macOS an unset DOCKER_HOST makes dockerhost.Environment refuse,
	// before the stub runs, whenever the `ze` Colima profile is stopped.
	t.Setenv("DOCKER_HOST", "unix:///nonexistent/ze-test-docker-stub.sock")

	fixture := newDemoFixture(t)
	fixture.setPlatform(t, "term", "linux")
	var output bytes.Buffer
	engine := New(Options{
		Root:         fixture.root,
		ArtifactRoot: fixture.artifacts,
		Executor:     fixture.execute,
		Lookup:       func(string) (string, error) { return "fixture-ffmpeg", nil },
		Output:       &output,
		LockWait:     30 * time.Millisecond,
		LockPoll:     time.Millisecond,
	})

	for _, render := range []struct {
		name string
		run  func() error
	}{
		{"all", func() error { _, err := engine.RenderAll("26.41.61"); return err }},
		{"one", func() error { _, err := engine.RenderOne("term", "26.41.61"); return err }},
		// The renderer's validate mode runs ze-demo in containers too.
		{"validate", func() error { _, err := engine.validationCheckAll(); return err }},
	} {
		err := render.run()
		if err == nil {
			t.Fatalf("render %s proceeded on a kernel lacking XFRM_MSG_MIGRATE_STATE", render.name)
		}
		for _, want := range []string{"ipsec-mobike", "CONFIG_XFRM_MIGRATE", "6.8.0-117-generic"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("render %s refusal does not name %q: %v", render.name, want, err)
			}
		}
	}
	for _, command := range fixture.commands {
		if len(command.Args) > 1 && command.Args[1] == "run" {
			t.Errorf("a container started after the refusal: %v", command.Args)
		}
	}
	recorded, err := os.ReadFile(record) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatalf("read the docker record: %v", err)
	}
	if !strings.Contains(string(recorded), filepath.Join(fixture.root, "tmp", "terminal-demos", "bin", "ze")) {
		t.Errorf("the probe did not mount the demo binary:\n%s", recorded)
	}
	// Every demo container runs the renderer image, and this engine reaches
	// docker through the stub, so the record is where a started one shows.
	if strings.Contains(string(recorded), "fixture-renderer:3") {
		t.Errorf("the renderer image was used after the refusal:\n%s", recorded)
	}
}

// VALIDATES: a render whose kernel check passes probes with the demo binary
// once per render and then proceeds to the validators.
// PREVENTS: a check wired after the first container, or against another binary.
func TestRenderChecksKernelWithTheDemoBinary(t *testing.T) {
	fixture := newDemoFixture(t)
	fixture.setPlatform(t, "term", "linux")
	var output bytes.Buffer
	if _, err := fixture.engine(&output).RenderOne("term", "26.41.61"); err != nil {
		t.Fatalf("render: %v\n%s", err, output.String())
	}
	want := filepath.Join(fixture.root, "tmp", "terminal-demos", "bin", "ze")
	if len(fixture.kernelChecked) != 1 || fixture.kernelChecked[0] != want {
		t.Fatalf("kernel checks = %v, want one with %s", fixture.kernelChecked, want)
	}
}

// setPlatform rewrites the platform one demo of the fixture's manifest declares.
func (f *demoFixture) setPlatform(t *testing.T, id, platform string) {
	t.Helper()
	path := filepath.Join(f.root, "demos", "terminal", "manifest.json")
	data, err := os.ReadFile(path) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	for index := range manifest.Demos {
		if manifest.Demos[index].ID == id {
			manifest.Demos[index].Platform = platform
			writeJSON(t, path, manifest)
			return
		}
	}
	t.Fatalf("the fixture manifest declares no demo %q", id)
}

// VALIDATES: a render whose selected demos are all portable makes no kernel
// check, while one demo of any other platform in the selection brings the check
// back for the whole run, in render all and in validate mode alike.
// PREVENTS: a portable demo refused for a kernel feature it never uses, and a
// Linux demo recorded unchecked because a portable one is recorded beside it or
// because its platform word is one the recorder does not know.
func TestOnlyPortableDemosSkipTheKernelCheck(t *testing.T) {
	one := func(engine *Engine) error { _, err := engine.RenderOne("term", "26.41.61"); return err }
	all := func(engine *Engine) error { _, err := engine.RenderAll("26.41.61"); return err }
	validate := func(engine *Engine) error { _, err := engine.validationCheckAll(); return err }
	for _, test := range []struct {
		name     string
		platform string
		run      func(*Engine) error
		checks   int
	}{
		{"one portable demo", platformPortable, one, 0},
		{"every demo, all portable", platformPortable, all, 0},
		{"validate, all portable", platformPortable, validate, 0},
		{"one Linux demo", "linux", one, 1},
		{"every demo, one of them Linux", "linux", all, 1},
		{"validate, one of them Linux", "linux", validate, 1},
		{"a platform word nobody declared", "Portable", one, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDemoFixture(t)
			fixture.setPlatform(t, "term", test.platform)
			var output bytes.Buffer
			if err := test.run(fixture.engine(&output)); err != nil {
				t.Fatalf("run: %v\n%s", err, output.String())
			}
			if len(fixture.kernelChecked) != test.checks {
				t.Errorf("kernel checks = %v, want %d", fixture.kernelChecked, test.checks)
			}
		})
	}
	if !needsKernelCheck(nil) {
		t.Error("a selection that names no demo skips the kernel check")
	}
}
