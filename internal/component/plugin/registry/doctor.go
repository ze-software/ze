// Design: docs/features/ai-first.md -- plugin doctor check registration
// Related: registry.go -- Registration struct (DoctorChecks field)

package registry

import (
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DoctorCheckContext is the runtime context for plugin doctor checks.
// Tree is *config.Tree and Platform is *host.PlatformInfo, typed as any
// because this leaf package cannot import those types without cycles.
type DoctorCheckContext struct {
	Tree      any
	ConfigDir string
	Platform  any

	// DaemonConfig is true when the running daemon checks its own
	// configuration. The plugin's runtime check answers in the same report
	// then, so a check leaves out each fact the runtime check reports.
	DaemonConfig bool
}

// DoctorCheckFunc is the function signature for a plugin doctor check.
type DoctorCheckFunc func(DoctorCheckContext) []rpc.DoctorCheckDiagnostic

// DoctorCheckDef declares a doctor readiness check provided by a plugin.
type DoctorCheckDef struct {
	Name         string
	Phase        rpc.DoctorCheckPhase
	Order        int
	Dependencies []string
	Platforms    []string
	Codes        []string
	Check        DoctorCheckFunc
}

// PluginDoctorCheck pairs a plugin name with its doctor check definition.
type PluginDoctorCheck struct {
	PluginName string
	DoctorCheckDef
}

// PluginDoctorChecks returns all doctor checks declared by registered plugins.
// Each definition is a copy that shares no slice with the registry
// (cloneDoctorCheck), so a caller that writes into it changes nothing the
// next call answers.
func PluginDoctorChecks() []PluginDoctorCheck {
	mu.RLock()
	defer mu.RUnlock()

	var result []PluginDoctorCheck
	for _, reg := range plugins {
		for index := range reg.DoctorChecks {
			result = append(result, PluginDoctorCheck{
				PluginName:     reg.Name,
				DoctorCheckDef: cloneDoctorCheck(&reg.DoctorChecks[index]),
			})
		}
	}
	return result
}

func validateDoctorCheckDef(pluginName string, idx int, dc DoctorCheckDef) error {
	var tb textbuf.Buffer
	p := tb.Str("plugin ").Quoted(pluginName).Str(" doctor check [").Int(int64(idx)).Byte(']').String()
	if dc.Name == "" || !isKebabCase(dc.Name) {
		return fmt.Errorf("%w: %s: invalid name %q", ErrInvalidDoctorCheck, p, dc.Name)
	}
	if !dc.Phase.Valid() {
		return fmt.Errorf("%w: %s: invalid phase %q", ErrInvalidDoctorCheck, p, dc.Phase)
	}
	// A runtime check reads the plugin's live state, which lives in the
	// plugin's own process. The function a DoctorCheckDef carries runs in the
	// process that answers, so for a forked plugin it would read the daemon's
	// empty copy and report a healthy box it never looked at. The one owner of a
	// plugin runtime check is the doctor callback on the daemon route
	// (collectDoctorChecksFrom), reached internal and forked alike.
	if dc.Phase == rpc.DoctorPhaseRuntime {
		return fmt.Errorf("%w: %s: phase %q cannot be a registered function: declare %q in the sdk.Registration DoctorChecks and answer it with OnDoctorCheck",
			ErrInvalidDoctorCheck, p, dc.Phase, dc.Name)
	}
	if dc.Check == nil {
		return fmt.Errorf("%w: %s: nil check function", ErrInvalidDoctorCheck, p)
	}
	if len(dc.Dependencies) == 0 {
		return fmt.Errorf("%w: %s: missing dependencies", ErrInvalidDoctorCheck, p)
	}
	if len(dc.Platforms) == 0 {
		return fmt.Errorf("%w: %s: missing platforms", ErrInvalidDoctorCheck, p)
	}
	seenPlatform := make(map[string]struct{}, len(dc.Platforms))
	for _, plat := range dc.Platforms {
		if !validDoctorPlatform(plat) {
			return fmt.Errorf("%w: %s: invalid platform %q", ErrInvalidDoctorCheck, p, plat)
		}
		if _, dup := seenPlatform[plat]; dup {
			return fmt.Errorf("%w: %s: duplicate platform %q", ErrInvalidDoctorCheck, p, plat)
		}
		seenPlatform[plat] = struct{}{}
	}
	if len(dc.Codes) == 0 {
		return fmt.Errorf("%w: %s: missing codes", ErrInvalidDoctorCheck, p)
	}
	seenCode := make(map[string]struct{}, len(dc.Codes))
	for _, code := range dc.Codes {
		if !strings.HasPrefix(code, "doctor-") {
			return fmt.Errorf("%w: %s: code %q must have doctor- prefix", ErrInvalidDoctorCheck, p, code)
		}
		if _, dup := seenCode[code]; dup {
			return fmt.Errorf("%w: %s: duplicate code %q", ErrInvalidDoctorCheck, p, code)
		}
		seenCode[code] = struct{}{}
	}
	return nil
}

var validDoctorPlatforms = map[string]struct{}{"any": {}}

// RegisterDoctorPlatforms adds valid platform names for doctor check validation.
// Called from host package init() to register platform type strings. After
// Seal it panics and records nothing.
func RegisterDoctorPlatforms(platforms []string) {
	mu.Lock()
	defer mu.Unlock()
	panicIfSealedLocked("RegisterDoctorPlatforms", "doctor platforms", textbuf.Join(platforms, ","))
	for _, p := range platforms {
		validDoctorPlatforms[p] = struct{}{}
	}
}

func validDoctorPlatform(platform string) bool {
	_, ok := validDoctorPlatforms[platform]
	return ok
}

func isKebabCase(s string) bool {
	if s == "" {
		return false
	}
	prev := true
	for i := range len(s) {
		c := s[i]
		if c == '-' {
			if prev {
				return false
			}
			prev = true
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			prev = false
			continue
		}
		return false
	}
	return !prev
}
