// Design: docs/architecture/container/runtime.md -- cgroup v2 eBPF device allowlist and host device resolution

package container

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cilium/ebpf/asm"
	devices "github.com/opencontainers/cgroups/devices/config"
)

// TestBuildDeviceFilterInstructionsCoversDefaultsAndWildcards proves the pure-Go
// eBPF program builder emits valid CGroupDevice context loads, allows the
// default devices plus /dev/ptmx and wildcard /dev/pts/*, supports custom
// char/block rules, ends with default-deny (R0=0; exit), and refuses unsupported
// types or permissions.
func TestBuildDeviceFilterInstructionsCoversDefaultsAndWildcards(t *testing.T) {
	rules := append(defaultDeviceRules(),
		&devices.Rule{Type: devices.BlockDevice, Major: 7, Minor: 0, Permissions: "r", Allow: true},
		&devices.Rule{Type: devices.CharDevice, Major: 10, Minor: 200, Permissions: "rwm", Allow: true},
	)
	insns, err := buildDeviceFilterInstructions(rules)
	if err != nil {
		t.Fatalf("buildDeviceFilterInstructions failed: %v", err)
	}
	if len(insns) < 10 {
		t.Fatalf("expected non-trivial instruction stream, got %d instructions", len(insns))
	}
	// First instruction must load access_type from ctx offset 0.
	first := insns[0]
	if first.OpCode != asm.LoadMemOp(asm.Word) || first.Src != asm.R1 || first.Offset != 0 {
		t.Errorf("first instruction = %+v, want LDX W R2, [R1+0]", first)
	}
	// Last two instructions must be default-deny: Mov R0, 0; Return.
	lastTwo := insns[len(insns)-2:]
	if lastTwo[0].OpCode != asm.Mov.Op(asm.ImmSource) || lastTwo[0].Dst != asm.R0 || lastTwo[0].Constant != 0 {
		t.Errorf("penultimate instruction = %+v, want MOV64 R0, 0", lastTwo[0])
	}
	if lastTwo[1].OpCode != asm.Return().OpCode {
		t.Errorf("last instruction = %+v, want EXIT", lastTwo[1])
	}

	// Verify /dev/pts wildcard minor (136:*) produces a major check without a minor check.
	ptsOnly, err := buildDeviceFilterInstructions([]*devices.Rule{
		{Type: devices.CharDevice, Major: 136, Minor: devices.Wildcard, Permissions: "rwm", Allow: true},
	})
	if err != nil {
		t.Fatalf("pts-only build failed: %v", err)
	}
	var sawMajor136, sawMinorCheck bool
	for _, ins := range ptsOnly {
		if ins.OpCode == asm.JNE.Op(asm.ImmSource) && ins.Dst == asm.R2 && ins.Constant == 136 {
			sawMajor136 = true
		}
		if ins.OpCode == asm.JNE.Op(asm.ImmSource) && ins.Dst == asm.R5 {
			sawMinorCheck = true
		}
	}
	if !sawMajor136 {
		t.Error("expected major==136 check for /dev/pts wildcard rule")
	}
	if sawMinorCheck {
		t.Error("unexpected minor check on wildcard /dev/pts rule")
	}

	// Unsupported fifo type and unknown permission must fail closed.
	if _, err := buildDeviceFilterInstructions([]*devices.Rule{{Type: devices.FifoDevice, Permissions: "rw"}}); err == nil {
		t.Error("expected error for fifo device rule")
	}
	if _, err := buildDeviceFilterInstructions([]*devices.Rule{{Type: devices.CharDevice, Major: 1, Minor: 3, Permissions: "x"}}); err == nil {
		t.Error("expected error for unknown permission bit")
	}
}

// TestResolveHostDeviceRefusesMissingAndRegularFiles proves resolveHostDevice
// rejects missing paths and regular files with operator errors.
func TestResolveHostDeviceRefusesMissingAndRegularFiles(t *testing.T) {
	regular := filepath.Join(t.TempDir(), "not-a-device")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveHostDevice("web", deviceConfig{name: "bad", hostPath: regular, containerPath: "/dev/bad"}); err == nil {
		t.Error("expected refusal for regular file")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := resolveHostDevice("web", deviceConfig{name: "bad", hostPath: missing, containerPath: "/dev/bad"}); err == nil {
		t.Error("expected refusal for missing host device")
	}
}
