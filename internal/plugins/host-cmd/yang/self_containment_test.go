package yang

import (
	"strings"
	"testing"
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

	for _, retired := range []string{
		`ze:command "ze-host:show-cpu"`,
		`ze:command "ze-host:show-nic"`,
		`ze:command "ze-host:show-dmi"`,
		`ze:command "ze-host:show-memory"`,
		`ze:command "ze-host:show-thermal"`,
		`ze:command "ze-host:show-storage"`,
		`ze:command "ze-host:show-kernel"`,
		`ze:command "ze-host:show-platform"`,
		"container cpu",
		"container nic",
		"container dmi",
		"container memory",
		"container thermal",
		"container storage",
		"container kernel {",
		"container platform",
		"container all",
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-host-cmd.yang must NOT declare retired %q (sections moved to pipes on show host)", retired)
		}
	}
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

func TestHostCmdSchemaOwnsSystemKernelLog(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-host:show-system-kernel-log"`,
		"container kernel-log",
	} {
		if !strings.Contains(ZeHostCmd.SourceText(), want) {
			t.Errorf("ze-host-cmd.yang must declare %q so removing host removes the surface", want)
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
