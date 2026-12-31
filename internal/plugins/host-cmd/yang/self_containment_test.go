// Design: docs/architecture/host/inventory.md -- host-cmd YANG schema self-containment checks
// Related: ze-host-cmd.yang -- show host, show system kernel, and show system kernel log schema

package yang

import (
	"strings"
	"testing"
)

const (
	containerKernelHeader    = "container kernel {"
	containerKernelLogHeader = "container log {"
)

func TestHostCmdSchemaOwnsShowHost(t *testing.T) {
	src := ZeHostCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-host:show-all"`,
		"container host",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ze-host-cmd.yang must declare %q so removing host removes the surface", want)
		}
	}

	hostBlock, ok := yangContainerBlock(src, "container host {")
	if !ok {
		t.Fatal("ze-host-cmd.yang must declare container host { ... }")
	}

	for _, retired := range []string{
		`ze:command "ze-host:show-cpu"`,
		`ze:command "ze-host:show-nic"`,
		`ze:command "ze-host:show-dmi"`,
		`ze:command "ze-host:show-memory"`,
		`ze:command "ze-host:show-thermal"`,
		`ze:command "ze-host:show-storage"`,
		`ze:command "ze-host:show-kernel"`,
		`ze:command "ze-host:show-platform"`,
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-host-cmd.yang must NOT declare retired %q (sections moved to pipes on show host)", retired)
		}
	}

	for _, retired := range []string{
		"container cpu",
		"container nic",
		"container dmi",
		"container memory",
		"container thermal",
		"container storage",
		containerKernelHeader,
		"container platform",
		"container all",
	} {
		if strings.Contains(hostBlock, retired) {
			t.Errorf("container host in ze-host-cmd.yang must NOT declare retired %q (sections moved to pipes on show host)", retired)
		}
	}
}

// yangContainerBlock extracts the balanced `{ ... }` block starting at header
// from src so self-containment checks can scope assertions to one container
// subtree (for example distinguishing retired `show host kernel` from active
// `show system kernel`).
func yangContainerBlock(src, header string) (string, bool) {
	start := strings.Index(src, header)
	if start < 0 {
		return "", false
	}
	braceStart := strings.IndexByte(src[start:], '{')
	if braceStart < 0 {
		return "", false
	}
	depth := 0
	for i := start + braceStart; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[start : i+1], true
			}
		}
	}
	return "", false
}

// TestHostCmdSchemaDeclaresBareShowHost pins the bare `show host` path as the
// single hardware inventory command (retiring the duplicate `show host all`).
//
// VALIDATES: `container host` carries the lone `ze:command "ze-host:show-all"`
// declaration so bare `show host` serves the structured tree and `show host all`
// is deleted rather than hidden.
func TestHostCmdSchemaDeclaresBareShowHost(t *testing.T) {
	const decl = `ze:command "ze-host:show-all"`
	if got := strings.Count(ZeHostCmd.SourceText(), decl); got != 1 {
		t.Errorf("ze-host-cmd.yang has %d %s declarations, want 1 (container host alone; container all retired)", got, decl)
	}
}

// TestHostCmdSchemaOwnsShowHostTrend pins `show host trend` in the host
// command plugin's own schema.
//
// VALIDATES: ze-host-cmd.yang declares `show host trend` under the wire
// method the plugin's handler registers (show_trend.go).
// PREVENTS: a handler with no YANG node, which no command surface can reach.
func TestHostCmdSchemaOwnsShowHostTrend(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-host:show-trend"`,
		"container trend",
	} {
		if !strings.Contains(ZeHostCmd.SourceText(), want) {
			t.Errorf("ze-host-cmd.yang must declare %q so removing host removes the surface", want)
		}
	}
}

// TestHostCmdSchemaOwnsSystemKernelLog pins `show system kernel log` as a child
// of `container kernel` in the host command plugin's own schema.
//
// VALIDATES: `container log` under `container system` > `container kernel`
// carries `ze:command "ze-host:show-system-kernel-log"`.
// PREVENTS: a handler with no YANG node, or a hyphenated `kernel-log` token
// beside the kernel command.
func TestHostCmdSchemaOwnsSystemKernelLog(t *testing.T) {
	systemBlock, ok := yangContainerBlock(ZeHostCmd.SourceText(), "container system {")
	if !ok {
		t.Fatal("ze-host-cmd.yang must declare container system { ... }")
	}
	if strings.Contains(systemBlock, "container kernel-log") {
		t.Error("container system must not declare container kernel-log beside container kernel")
	}
	kernelBlock, ok := yangContainerBlock(systemBlock, containerKernelHeader)
	if !ok {
		t.Fatal("container system in ze-host-cmd.yang must declare container kernel { ... }")
	}
	logBlock, ok := yangContainerBlock(kernelBlock, containerKernelLogHeader)
	if !ok {
		t.Fatal("container kernel in ze-host-cmd.yang must declare container log { ... } so removing host removes the surface")
	}
	const wantCmd = `ze:command "ze-host:show-system-kernel-log"`
	if !strings.Contains(logBlock, wantCmd) {
		t.Errorf("container system > container kernel > container log must declare %s", wantCmd)
	}
}

// TestHostCmdSchemaOwnsSystemKernel pins `show system kernel` under `container
// system` in the host command plugin's own schema.
//
// VALIDATES: ze-host-cmd.yang declares `container kernel` inside `container
// system` with `ze:command "ze-host:show-system-kernel"`, stopping at the
// subject: its one child container is `log`, a command of its own, and neither
// declares an input leaf.
// PREVENTS: a handler with no YANG node, or view subcommands/input leaves
// drifting onto `show system kernel`.
func TestHostCmdSchemaOwnsSystemKernel(t *testing.T) {
	systemBlock, ok := yangContainerBlock(ZeHostCmd.SourceText(), "container system {")
	if !ok {
		t.Fatal("ze-host-cmd.yang must declare container system { ... }")
	}
	kernelBlock, ok := yangContainerBlock(systemBlock, containerKernelHeader)
	if !ok {
		t.Fatal("container system in ze-host-cmd.yang must declare container kernel { ... }")
	}
	logBlock, ok := yangContainerBlock(kernelBlock, containerKernelLogHeader)
	if !ok {
		t.Fatal("container system > container kernel must declare its one child, container log { ... }")
	}
	// The child is judged by the same rule as its parent, each on its own text,
	// so a second child or a leaf in either block is found.
	kernelOwn := strings.Replace(kernelBlock, logBlock, "", 1)
	const wantCmd = `ze:command "ze-host:show-system-kernel"`
	if !strings.Contains(kernelOwn, wantCmd) {
		t.Errorf("container system > container kernel must declare %s", wantCmd)
	}
	for name, body := range map[string]string{
		"container kernel":                 strings.TrimPrefix(kernelOwn, containerKernelHeader),
		"container kernel > container log": strings.TrimPrefix(logBlock, containerKernelLogHeader),
	} {
		for _, forbidden := range []string{"container ", "leaf ", "leaf-list "} {
			if strings.Contains(body, forbidden) {
				t.Errorf("container system > %s must stop at the subject with no %q declarations", name, forbidden)
			}
		}
	}
}

// TestHostRequestCmdSchemaOwnsStorageGrow pins the grow command in the host
// command plugin's own schema.
//
// VALIDATES: ze-host-request-cmd.yang declares `request system storage grow`
// under the wire method the plugin's handler registers.
// PREVENTS: a handler with no YANG node, which no command surface can reach.
func TestHostRequestCmdSchemaOwnsStorageGrow(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-host:request-system-storage-grow"`,
		"container request",
		"container system",
		"container storage",
		"container grow",
	} {
		if !strings.Contains(ZeHostRequestCmd.SourceText(), want) {
			t.Errorf("ze-host-request-cmd.yang must declare %q so removing host removes the surface", want)
		}
	}
}

func TestHostSetCmdSchemaOwnsSetFileDescriptors(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-host:set-system-file-descriptors"`,
		"container file-descriptors",
	} {
		if !strings.Contains(ZeHostSetCmd.SourceText(), want) {
			t.Errorf("ze-host-set-cmd.yang must declare %q so removing host removes the surface", want)
		}
	}
}
