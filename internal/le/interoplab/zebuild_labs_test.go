// zebuild_labs_test.go is the external test package, because these two tests
// read what the five LABS declare and a lab imports interoplab. The producer's
// own tests are zebuild_test.go, inside the package, where the process runner
// seam lives.
package interoplab_test

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	goversionpin "github.com/ze-software/ze/internal/le/go/versionpin"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/bgp"
	"github.com/ze-software/ze/internal/le/interoplab/ipsec"
	"github.com/ze-software/ze/internal/le/interoplab/l2tp"
	"github.com/ze-software/ze/internal/le/interoplab/pppoe"
	"github.com/ze-software/ze/internal/le/interoplab/radius"
	"github.com/ze-software/ze/internal/le/interoplab/radiussubscriber"
	"github.com/ze-software/ze/internal/le/interoplab/rsvpte"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/linuxle"
)

// declaredBinaries answers every binary the five interop labs stage, which is
// the one record of what a lab image expects to find in its build context.
func declaredBinaries() []interoplab.LabBinary {
	var all []interoplab.LabBinary
	all = append(all, bgp.LabBinaries()...)
	all = append(all, ipsec.LabBinaries()...)
	all = append(all, l2tp.LabBinaries()...)
	all = append(all, pppoe.LabBinaries()...)
	all = append(all, radius.LabBinaries()...)
	all = append(all, radiussubscriber.LabBinaries()...)
	all = append(all, rsvpte.LabBinaries()...)
	return all
}

// VALIDATES: no lab image carries a Go compiler -- every tracked test/interop*/Dockerfile.ze copies a prebuilt binary in.
// PREVENTS: a fourth lab written back into the shape the kernel killed three times on an idle 31 GiB host, and the 40m39s build it also caused.
func TestZeDockerfilesCarryNoCompiler(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the checkout root: %v", err)
	}
	// The walk finds the files rather than a list naming them, so a lab added
	// later is judged without this test being edited.
	matches, err := filepath.Glob(filepath.Join(root, "test", "interop*", "Dockerfile.ze"))
	if err != nil {
		t.Fatalf("walk the lab Dockerfiles: %v", err)
	}
	if len(matches) < 5 {
		t.Fatalf("the walk found %d lab Dockerfiles, and this repository has five labs: %v", len(matches), matches)
	}

	for _, match := range matches {
		body, readErr := os.ReadFile(match) //nolint:gosec // a test reads the checkout it was pointed at
		if readErr != nil {
			t.Fatalf("read %s: %v", match, readErr)
		}
		number := 0
		for line := range strings.SplitSeq(string(body), "\n") {
			number++
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.Contains(trimmed, "go build") {
				t.Errorf("%s:%d compiles inside the image: %s", match, number, trimmed)
			}
			// The needle comes from the Go version gate rather than from a
			// literal here, which keeps one declaration of the image name and
			// keeps this line off that gate's carrier walk.
			if strings.HasPrefix(strings.ToUpper(trimmed), "FROM ") {
				if strings.Contains(trimmed, goversionpin.ImagePrefix) {
					t.Errorf("%s:%d names a golang base image: %s", match, number, trimmed)
				}
			}
		}
	}
}

// VALIDATES: .dockerignore admits every staging path the labs declare, and the file's negations name nothing the labs do not.
// PREVENTS: R-3, a `docker build` that fails at the COPY with "file not found" because bin/ is excluded and the negation was never written.
func TestDockerIgnoreAdmitsEveryStagedLabBinary(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the checkout root: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(root, ".dockerignore")) //nolint:gosec // a test reads the checkout it was pointed at
	if err != nil {
		t.Fatalf("read .dockerignore: %v", err)
	}

	var negated []string
	for line := range strings.SplitSeq(string(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "!") {
			continue
		}
		negated = append(negated, strings.TrimPrefix(trimmed, "!"))
	}

	declared := declaredBinaries()
	if len(declared) == 0 {
		t.Fatal("the five labs declare no staged binary at all")
	}
	for _, binary := range declared {
		if !slices.Contains(negated, binary.Output) {
			t.Errorf(".dockerignore does not admit %s, the path lab binary %q is staged at", binary.Output, binary.Name)
		}
	}

	// The other direction: a negation for a lab path no lab declares is a
	// staging path that moved and left its admission behind.
	for _, admitted := range negated {
		if !strings.HasPrefix(admitted, "bin/interop") && !strings.HasPrefix(admitted, "test/interop") {
			continue
		}
		if path.Ext(admitted) != "" || strings.HasSuffix(admitted, "/") {
			continue
		}
		if slices.ContainsFunc(declared, func(binary interoplab.LabBinary) bool { return binary.Output == admitted }) {
			continue
		}
		t.Errorf(".dockerignore admits %s, which no lab declares as a staging path", admitted)
	}
}

// VALIDATES: every interop lab stages its cross-compiled binaries under bin/.
// PREVENTS: a lab staging a build artifact under test/ or another source tree,
// which requires per-binary .gitignore entries and pollutes tracked directories.
func TestEveryStagedLabBinaryLandsUnderBin(t *testing.T) {
	declared := declaredBinaries()
	if len(declared) == 0 {
		t.Fatal("the interop labs declare no staged binary at all")
	}
	for _, binary := range declared {
		clean := path.Clean(filepath.ToSlash(binary.Output))
		if !strings.HasPrefix(clean, "bin/") {
			t.Errorf("lab binary %q stages at %q, want a path under bin/", binary.Name, binary.Output)
		}
	}
}

// VALIDATES: every lab stages a ze that Suite.Run can probe the daemon's
// kernel with (StagedZePath answers a path inside that lab's build context).
// PREVENTS: a lab whose suite names no staged ze, which Suite.Run refuses at
// the start of every run rather than at review.
func TestEveryLabStagesTheZeTheKernelCheckRuns(t *testing.T) {
	for name, binaries := range map[string][]interoplab.LabBinary{
		"bgp":               bgp.LabBinaries(),
		"ipsec":             ipsec.LabBinaries(),
		"l2tp":              l2tp.LabBinaries(),
		"pppoe":             pppoe.LabBinaries(),
		"radius":            radius.LabBinaries(),
		"radius-subscriber": radiussubscriber.LabBinaries(),
		"rsvpte":            rsvpte.LabBinaries(),
	} {
		staged := interoplab.StagedZePath("/checkout", binaries)
		if !strings.HasPrefix(staged, "/checkout/bin/interop") {
			t.Errorf("lab %s stages no ze for the kernel check: %q", name, staged)
		}
	}
}

// VALIDATES: AC-3 wiring. The BGP lab declares le's start probe, and every
// lab that stages le declares the same one (linuxle.StartProbe), so the
// preflight runs le once before any image carries it.
// PREVENTS: the c77a8dd2f3 class: a le that panics at start passing preflight
// in a lab whose declaration forgot the probe.
func TestEveryLabThatStagesLeDeclaresItsStartProbe(t *testing.T) {
	bgpLe := slices.IndexFunc(bgp.LabBinaries(), func(binary interoplab.LabBinary) bool { return binary.Name == linuxle.Name })
	if bgpLe < 0 {
		t.Fatal("the BGP lab stages no le, and its helper containers run one")
	}
	if got := bgp.LabBinaries()[bgpLe].StartProbe; !slices.Equal(got, []string{"help"}) {
		t.Errorf("the BGP lab's le declares start probe %q, want [help]", got)
	}
	staged := 0
	for _, binary := range declaredBinaries() {
		if binary.Name != linuxle.Name {
			continue
		}
		staged++
		if !slices.Equal(binary.StartProbe, linuxle.StartProbe()) {
			t.Errorf("%s stages le with start probe %q, want %q", binary.Output, binary.StartProbe, linuxle.StartProbe())
		}
	}
	if staged < 2 {
		t.Errorf("found %d labs staging le, and the BGP and L2TP labs both do", staged)
	}
}
