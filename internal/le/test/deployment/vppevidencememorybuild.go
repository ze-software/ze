// Design: docs/architecture/testing/interop.md -- encrypted traffic through a VPP that ze starts from memory
// Overview: vppevidencememory.go -- the scenarios that run in these containers
// Related: daemonbuild.go -- the daemon without VPP that the other proofs build
//
// The container of ze holds the ze program, its configuration and tools. It never
// holds the checkout: earlier runs left files of VPP below tmp, and the proof is
// that ze needs none.
package testdeployment

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// vppMemoryImage holds ip, ping, wg, tcpdump and pgrep, and nothing of VPP.
	vppMemoryImage = "ze-vpp-memory"
	// vppMemoryZe is the ze that carries VPP, in its container.
	vppMemoryZe = "/usr/local/bin/ze"
	// vppMemoryRunDir is the run folder of VPP below the scratch folder of a run.
	vppMemoryRunDir = "run"
	// memoryLibraryDir holds the library that answers the file calls of VPP.
	memoryLibraryDir = "internal/core/programbundle/memlib"
	readlinkSymbol   = "readlink"
)

// vppMemoryZeRel answers where the ze that carries VPP is written, below the
// checkout. It has a name of its own, because daemonRel is a ze without VPP.
func vppMemoryZeRel(goarch string, withoutReadlink bool) string {
	name := "ze-vpp-linux-"
	if withoutReadlink {
		name = "ze-vpp-no-readlink-linux-"
	}
	return filepath.Join("tmp", "evidence", "bin", name+goarch)
}

// runFromMemory runs one scenario in which ze carries VPP, in a container of its
// own, and adds what it proves to started.
func (v *VPP) runFromMemory(started VPPReport, step *vppEvidenceRunStep) (report VPPReport, err error) {
	report = started
	report.Passed = false
	entry, manifest, err := v.cachedVPPBundle()
	if err != nil {
		return report, err
	}
	zeRel := vppMemoryZeRel(v.Goarch, step.withoutReadlink)
	if err := buildCheckedDaemonAt(v.ctx, v.Tree, zeRel, step.kernel, func() error {
		return v.buildZeWithVPP(entry, zeRel, step.withoutReadlink)
	}); err != nil {
		return report, err
	}
	if err := v.checkReceiveBuffer([]vppEvidenceRunStep{*step}); err != nil {
		return report, err
	}
	// vppctl comes from this image, in a container beside the one of ze.
	if err := v.readyImage(); err != nil {
		return report, err
	}
	if err := v.buildMemoryImage(); err != nil {
		return report, err
	}
	work, err := scratchDir(v.Tree, "vpp-memory-")
	if err != nil {
		return report, err
	}
	for _, directory := range []string{"ze", vppMemoryRunDir} {
		if err := os.MkdirAll(filepath.Join(work, directory), 0o750); err != nil {
			return report, err
		}
	}

	report.Image, report.Container, report.Interface = vppMemoryImage, memoryContainerName(""), ""
	remove, err := startProofContainer(v.ctx, v.Docker, v.memoryContainerSpec(report.Container, work, zeRel))
	if remove != nil {
		defer func() { report.ContainerRemoval = joinRemovals(report.ContainerRemoval, remove()) }()
	}
	if err != nil {
		return report, fmt.Errorf("start the container of ze: %w", err)
	}
	commandLine := memoryContainerName("vppctl-")
	removeCLI, err := startProofContainer(v.ctx, v.Docker, v.vppctlContainerSpec(commandLine, work))
	if removeCLI != nil {
		defer func() { report.ContainerRemoval = joinRemovals(report.ContainerRemoval, removeCLI()) }()
	}
	if err != nil {
		return report, fmt.Errorf("start the container of vppctl: %w", err)
	}

	v.carried, v.cliContainer = manifest, commandLine
	defer func() { v.carried, v.cliContainer = nil, "" }()
	v.cleanManagedVPPSockets(report.Container)
	scenario, err := step.run(report.Container, work)
	if err != nil {
		return report, err
	}
	if report.Version == "" {
		report.Version = v.version
	}
	failed := appendVPPScenario(&report, scenario)
	if err := v.checkDaemonsStopped(); err != nil {
		return report, err
	}
	report.Passed = !failed
	return report, nil
}

func memoryContainerName(role string) string {
	return strings.Replace(vppEvidenceContainerName(), "evidence-", "memory-"+role, 1)
}

func joinRemovals(reasons ...string) string {
	return strings.Join(slices.DeleteFunc(reasons, func(reason string) bool { return reason == "" }), "; ")
}

// memoryContainerSpec answers the container in which ze starts VPP from memory.
//
// NET_ADMIN is for the TAP devices of VPP and the links of the lab, NET_RAW for ping
// and tcpdump, and SYS_ADMIN for `ip netns`. VPP opens /dev/net/tun and
// /dev/vhost-net for its TAP devices. There is no other device and no --privileged,
// so no network card of the host is in reach.
func (v *VPP) memoryContainerSpec(name, work, zeRel string) interoplab.DetachedContainer {
	return interoplab.DetachedContainer{
		Name:              name,
		Image:             vppMemoryImage,
		Capabilities:      []string{capabilityNetAdmin, vppBundleCapNetRaw, bgpCapabilitySysAdmin},
		Devices:           []string{vppBundleTunDevice, vppBundleVhostDevice},
		WritableNetSysctl: true,
		Mounts: []interoplab.Mount{
			{Source: filepath.Join(v.Tree, zeRel), Target: vppMemoryZe, ReadOnly: true},
			{Source: work, Target: vppMount},
			{Source: filepath.Join(work, vppMemoryRunDir), Target: vppManagedRunDir},
		},
		Entrypoint: sleepProgram,
		Command:    []string{sleepForever},
	}
}

// vppctlContainerSpec answers the container that only runs vppctl. It shares the run
// folder of VPP, where the CLI socket is, and nothing else.
func (v *VPP) vppctlContainerSpec(name, work string) interoplab.DetachedContainer {
	return interoplab.DetachedContainer{
		Name:       name,
		Image:      v.Image,
		Platform:   v.Platform,
		Mounts:     []interoplab.Mount{{Source: filepath.Join(work, vppMemoryRunDir), Target: vppManagedRunDir}},
		Entrypoint: sleepProgram,
		Command:    []string{sleepForever},
	}
}

func (v *VPP) buildMemoryImage() error {
	folder := filepath.Join(v.Tree, "internal", "le", "test", "deployment", "testdata")
	image, err := v.Docker.Build(v.ctx, interoplab.ImageBuild{
		Name: vppMemoryImage, Tag: vppMemoryImage, Context: folder,
		Dockerfile: filepath.Join(folder, "Dockerfile.vppmemory"), Required: true, Progress: v.Progress,
	})
	if err != nil {
		return err
	}
	// The run uses the shared tag. The tag that this build owns is not needed.
	return v.Docker.ReleaseImage(context.WithoutCancel(v.ctx), image)
}

// buildZeWithVPP builds the ze that carries the VPP of entry, as a release does.
// withoutReadlink embeds the library that leaves readlink unanswered.
func (v *VPP) buildZeWithVPP(entry appliance.VPPBundleEntry, rel string, withoutReadlink bool) error {
	output := filepath.Join(v.Tree, rel)
	if err := os.MkdirAll(filepath.Dir(output), 0o750); err != nil {
		return err
	}
	work, err := scratchDir(v.Tree, "vpp-overlay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) //nolint:errcheck // a scratch folder of this build
	overlay := filepath.Join(work, "overlay.json")
	if err := appliance.WriteVPPOverlay(overlay, entry); err != nil {
		return err
	}
	if withoutReadlink {
		if err := overlayWithoutReadlink(v.Tree, v.Goarch, overlay); err != nil {
			return err
		}
	}
	toolchain, err := gotoolchain.New(v.Tree)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(v.ctx, buildTimeout)
	defer cancel()
	return buildcompile.BuildDaemon(ctx, v.Tree, buildcompile.DaemonBuild{
		Arch: v.Goarch, Overlay: overlay, Output: output,
		Version: toolchain.Version, Commit: toolchain.Commit, Date: toolchain.BuildDate,
	})
}

// overlayWithoutReadlink adds to the overlay file a copy of the committed library
// that does not export readlink. The checkout keeps the library as it is.
func overlayWithoutReadlink(tree, goarch, overlay string) error {
	library := path.Join(memoryLibraryDir, "memlib-"+goarch+".so")
	content, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(library))) //nolint:gosec // G304: a fixed name in the checkout
	if err != nil {
		return err
	}
	changed, err := hideReadlink(content)
	if err != nil {
		return fmt.Errorf("take readlink out of %s: %w", library, err)
	}
	replacement := filepath.Join(filepath.Dir(overlay), "library.so")
	if err := os.WriteFile(replacement, changed, 0o600); err != nil {
		return err
	}
	body, err := os.ReadFile(overlay) //nolint:gosec // G304: the overlay this build wrote
	if err != nil {
		return err
	}
	var file struct{ Replace map[string]string }
	if err := json.Unmarshal(body, &file); err != nil {
		return fmt.Errorf("read the overlay: %w", err)
	}
	if file.Replace == nil {
		return errors.New("the overlay replaces no file")
	}
	file.Replace[library] = replacement
	if body, err = json.Marshal(file); err != nil {
		return err
	}
	return os.WriteFile(overlay, body, 0o600)
}

// hideReadlink answers a copy of an ELF library in which the exported readlink has
// another name. The loader compares the whole name, so it finds the readlink of the
// C library in its place. No other byte changes.
func hideReadlink(library []byte) ([]byte, error) {
	before, err := dynamicNames(library)
	if err != nil {
		return nil, err
	}
	at := slices.Index(before, readlinkSymbol)
	if at < 0 {
		return nil, errors.New("the library does not export readlink")
	}
	file, err := elf.NewFile(bytes.NewReader(library))
	if err != nil {
		return nil, err
	}
	names := file.Section(".dynstr")
	if names == nil {
		return nil, errors.New("the library has no table of names")
	}
	table, err := names.Data()
	if err != nil {
		return nil, err
	}
	whole := []byte("\x00" + readlinkSymbol + "\x00")
	offset := bytes.Index(table, whole)
	if offset < 0 {
		return nil, errors.New("the name readlink shares its bytes with another name")
	}
	changed := slices.Clone(library)
	// The last letter: the table starts at names.Offset in the file.
	changed[names.Offset+uint64(offset)+uint64(len(readlinkSymbol))] = 'X'
	after, err := dynamicNames(changed)
	if err != nil {
		return nil, err
	}
	before[at] = "readlinX"
	if !slices.Equal(before, after) {
		return nil, errors.New("the change reached another name than readlink")
	}
	return changed, nil
}

func dynamicNames(library []byte) ([]string, error) {
	file, err := elf.NewFile(bytes.NewReader(library))
	if err != nil {
		return nil, err
	}
	symbols, err := file.DynamicSymbols()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(symbols))
	for i := range symbols {
		names = append(names, symbols[i].Name)
	}
	return names, nil
}
