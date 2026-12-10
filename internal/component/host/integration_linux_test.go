// VALIDATES: F17 (spec-web-ui-integrity) -- Host Hardware page shows populated
// data on Linux, not "No hardware information detected".
// PREVENTS: regression where _linux.go detectors silently return nil on a real
// kernel, causing the web UI to display the empty-inventory fallback.

//go:build integration && linux

package host

import (
	"testing"
)

func TestIntegration_DetectPopulatesInventory(t *testing.T) {
	d := &Detector{}
	inv, err := d.Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}

	if inv.CPU == nil {
		t.Fatal("CPU section is nil on a real Linux host")
	}
	if inv.CPU.LogicalCPUs < 1 {
		t.Errorf("CPU.LogicalCPUs = %d, want >= 1", inv.CPU.LogicalCPUs)
	}
	if inv.CPU.ModelName == "" {
		t.Error("CPU.ModelName is empty")
	}

	if inv.Memory == nil {
		t.Fatal("Memory section is nil on a real Linux host")
	}
	if inv.Memory.TotalBytes == 0 {
		t.Error("Memory.TotalBytes = 0, want > 0")
	}
	if inv.Memory.AvailableBytes == 0 {
		t.Error("Memory.AvailableBytes = 0, want > 0")
	}

	if inv.Kernel == nil {
		t.Fatal("Kernel section is nil on a real Linux host")
	}
	if inv.Kernel.Release == "" {
		t.Error("Kernel.Release is empty")
	}
	if inv.Kernel.Architecture == "" {
		t.Error("Kernel.Architecture is empty")
	}

	if inv.Host == nil {
		t.Fatal("Host section is nil on a real Linux host")
	}
	if inv.Host.UptimeSeconds == 0 {
		t.Error("Host.UptimeSeconds = 0, want > 0")
	}

	if inv.Platform == nil {
		t.Fatal("Platform section is nil on a real Linux host")
	}
	if inv.Platform.Type == PlatformUnknown {
		t.Error("Platform.Type = unknown, want a detected platform")
	}

	for _, e := range inv.Errors {
		t.Logf("detection error: path=%s err=%s", e.Path, e.Err)
	}
}

// VALIDATES: the package-level Detect, which the old `all` section answered
// with, populates at least one section on a real Linux kernel.
// PREVENTS: the default-detector entry point returning an empty inventory.
func TestIntegration_DetectSectionAll(t *testing.T) {
	inv, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if inv == nil {
		t.Fatal("Detect returned a nil inventory")
	}
	if inv.CPU == nil && inv.Memory == nil && inv.Kernel == nil {
		t.Error("Detect returned an inventory with no populated sections")
	}
}

// VALIDATES: each section the lazy `show host` tree reads through
// DefaultSectionDetector answers on a real Linux kernel.
// PREVENTS: a section reader that returns nil or an error on real hardware.
func TestIntegration_IndividualSections(t *testing.T) {
	det := DefaultSectionDetector()
	sections := []struct {
		name   string
		detect func() (bool, error)
	}{
		{sectionCPU, func() (bool, error) { v, err := det.DetectCPU(); return v != nil, err }},
		{sectionMemory, func() (bool, error) { v, err := det.DetectMemory(); return v != nil, err }},
		{sectionKernel, func() (bool, error) { v, err := det.DetectKernel(); return v != nil, err }},
		{sectionPlatform, func() (bool, error) { v, err := det.DetectPlatform(); return v != nil, err }},
	}
	for _, section := range sections {
		t.Run(section.name, func(t *testing.T) {
			present, err := section.detect()
			if err != nil {
				t.Fatalf("detect %s: %v", section.name, err)
			}
			if !present {
				t.Errorf("detect %s returned nil", section.name)
			}
		})
	}
}
