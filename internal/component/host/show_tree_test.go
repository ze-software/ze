package host

import (
	"strings"
	"testing"
)

// noProbeDetector fails the test on any hardware probe. An unknown branch word
// is refused before any section is detected, so a probe there is a defect.
type noProbeDetector struct{ t *testing.T }

func (d noProbeDetector) probed(section string) {
	d.t.Helper()
	d.t.Errorf("unknown branch word probed the %s section; want refusal before any detection", section)
}

func (d noProbeDetector) DetectHost() (*HostInfo, error) {
	d.probed(branchHost)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectPlatform() (*PlatformInfo, error) {
	d.probed(branchPlatform)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectKernel() (*KernelInfo, error) {
	d.probed(branchKernel)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectCPU() (*CPUInfo, error) {
	d.probed(branchCPU)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectMemory() (*MemoryInfo, error) {
	d.probed(branchMemory)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectNICs() ([]NICInfo, error) {
	d.probed(branchNICs)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectStorage() (*StorageInfo, error) {
	d.probed(branchStorage)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectThermal() (*ThermalInfo, error) {
	d.probed(branchThermal)
	return nil, ErrUnsupported
}

func (d noProbeDetector) DetectDMI() (*DMIInfo, error) {
	d.probed(branchDMI)
	return nil, ErrUnsupported
}

// VALIDATES: an unknown section word refused on `show host` names every valid
// branch, through the canonical treeBranchList(), on both refusal sites: the
// positional argument and the `| get` root branch.
// PREVENTS: a refusal that leaves the operator guessing the valid names, or one
// that hardcodes a parallel list that drifts from treeBranches. Replaces
// TestDetectSection_UnknownReturnsSentinel, whose DetectSection entry point was
// retired with the positional section commands.
func TestShowHost_UnknownSectionNamesBranches(t *testing.T) {
	const word = "not-a-section"
	branches := treeBranchList()

	t.Run("positional", func(t *testing.T) {
		refusal := RefuseShowHostPositionalArgs([]string{word})
		if refusal == nil {
			t.Fatalf("RefuseShowHostPositionalArgs(%q) = nil; want a refusal", word)
		}
		msg := refusal.Error()
		if !strings.Contains(msg, branches) {
			t.Errorf("refusal %q must contain treeBranchList() = %q", msg, branches)
		}
		if !strings.Contains(refusal.Problem(), word) {
			t.Errorf("refusal problem %q must echo the operator word %q", refusal.Problem(), word)
		}
		if refusal.Fix() == "" {
			t.Errorf("refusal %q carries no fix", msg)
		}
	})

	t.Run("get", func(t *testing.T) {
		val, err := EvaluateShowHost(noProbeDetector{t: t}, ShowRequest{GetPaths: []string{word}})
		if err == nil {
			t.Fatalf("EvaluateShowHost(| get %s) = %v, nil; want a refusal", word, val)
		}
		if val != nil {
			t.Errorf("EvaluateShowHost(| get %s) value = %v; want nil on refusal", word, val)
		}
		msg := err.Error()
		if !strings.Contains(msg, branches) {
			t.Errorf("refusal %q must contain treeBranchList() = %q", msg, branches)
		}
		if !strings.Contains(msg, word) {
			t.Errorf("refusal %q must echo the operator word %q", msg, word)
		}
	})
}

// VALIDATES: a 1 MiB operator word is echoed truncated to maxNameInError bytes
// plus the "...(truncated)" marker on both show host refusal sites, so each
// refusal stays at or under 4096 bytes.
// PREVENTS: a huge argv or `| get` path turning into a 1 MiB error string in
// logs and responses. Replaces TestDetectSection_UnknownNameCapped, whose
// DetectSection entry point was retired with the positional section commands.
func TestShowHost_UnknownNameCapped(t *testing.T) {
	const marker = "...(truncated)"
	const msgMax = 4096
	// Both sites lowercase the word before echoing it, so a lowercase word is
	// echoed byte for byte up to the cap.
	longWord := strings.Repeat("x", 1<<20)
	wantEcho := strings.Repeat("x", maxNameInError) + marker

	check := func(t *testing.T, msg string) {
		t.Helper()
		if len(msg) > msgMax {
			t.Errorf("refusal length = %d, want <= %d (the operator word must be truncated)", len(msg), msgMax)
		}
		if !strings.Contains(msg, wantEcho) {
			t.Errorf("refusal must echo the first %d bytes of the word followed by %q", maxNameInError, marker)
		}
		if strings.Contains(msg, strings.Repeat("x", maxNameInError+1)) {
			t.Errorf("refusal echoes more than %d bytes of the operator word", maxNameInError)
		}
	}

	t.Run("positional", func(t *testing.T) {
		refusal := RefuseShowHostPositionalArgs([]string{longWord})
		if refusal == nil {
			t.Fatal("RefuseShowHostPositionalArgs(1 MiB word) = nil; want a refusal")
		}
		check(t, refusal.Error())
	})

	t.Run("get", func(t *testing.T) {
		_, err := EvaluateShowHost(noProbeDetector{t: t}, ShowRequest{GetPaths: []string{longWord}})
		if err == nil {
			t.Fatal("EvaluateShowHost(| get <1 MiB word>) = nil error; want a refusal")
		}
		check(t, err.Error())
	})
}
