// Design: docs/research/vpp-deployment-reference.md -- registered startup requirements
// Related: register_startup_feature.go -- RegisterStartupFeature initialization boundary
// Related: startupconf.go -- renders the selected immutable requirements
// Related: link_hold.go -- link-hold coordination and deny-ACL hooks

package vpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// StartupLinkHold declares that VPP links wait for this startup feature before
// going admin up, and supplies the deny-ACL operations for links (such as
// tunnels) that pass packets while admin down. Every callback MUST be non-nil,
// MUST be safe for concurrent use, and MUST NOT call back into LinkHold or the
// interface backend while holding its own lock.
type StartupLinkHold struct {
	BindDenyACL   func(conn *Connector, swIfIndex uint32) error
	RemoveDenyACL func(conn *Connector, swIfIndex uint32) error
	SweepDenyACLs func(conn *Connector, keepWaiting map[uint32]bool) error
}

// StartupFeature is a raw registration declaration. RegisterStartupFeature
// validates and copies it before publication. Enabled reads the candidate
// configuration only; it MUST NOT retain or mutate that tree, or inspect or
// change the running data plane. Predicates MUST be safe for concurrent calls.
//
// Section is empty when the plugin reads no startup.conf section of its own.
// Loading the plugin is then the whole requirement, so Flags MUST be empty too:
// a flag has no section to be written in, and registration refuses it.
type StartupFeature struct {
	Plugin      string
	Section     string
	Flags       []string
	ConfigReads []string
	Enabled     func(*config.Tree) (bool, error)
	Runtime     *StartupRuntime
	LinkHold    *StartupLinkHold
	// NeededBy is set when VPP must not run without Plugin while the feature is
	// enabled: Ze then replaces a running VPP that lacks it. It names who needs the
	// plugin, for the message, such as "the firewall". When it is empty, Ze uses such
	// a VPP without the plugin and warns.
	NeededBy string
}

type startupFeature struct {
	name       string
	plugin     string
	section    string
	flags      []string
	reads      []string
	enabled    func(*config.Tree) (bool, error)
	runtime    *startupRuntime
	holdsLinks bool
	linkHold   *StartupLinkHold
	neededBy   string
}

type startupFeatureRegistry struct {
	mu       sync.RWMutex
	features map[string]startupFeature
}

var startupFeatures startupFeatureRegistry

func (r *startupFeatureRegistry) checkUnusedLocked(name string) error {
	if _, exists := r.features[name]; exists {
		return fmt.Errorf("VPP startup feature %q is already registered", name)
	}
	return nil
}

func (r *startupFeatureRegistry) insertLocked(name string, feature startupFeature) {
	if r.features == nil {
		r.features = make(map[string]startupFeature)
	}
	r.features[name] = feature
}

// register validates input and files it under name, answering the feature it
// filed. The config roots the feature reads are the caller's to add to the VPP
// plugin, and a caller that cannot add one MUST withdraw the feature.
// RegisterStartupFeature runs it on the package registry, so a test of a
// private registry exercises the production path. Safe for concurrent use.
func (r *startupFeatureRegistry) register(name string, input StartupFeature) (startupFeature, error) {
	feature, err := newStartupFeature(name, input)
	if err != nil {
		return startupFeature{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.checkUnusedLocked(name); err != nil {
		return startupFeature{}, err
	}
	r.insertLocked(name, feature)
	return feature, nil
}

// withdraw removes the feature register filed under name, so a registration
// that failed after it publishes nothing. Safe for concurrent use.
func (r *startupFeatureRegistry) withdraw(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.features, name)
}

func newStartupFeature(name string, input StartupFeature) (startupFeature, error) {
	if err := naming.ValidateNodeName("VPP startup feature", name, 63); err != nil {
		return startupFeature{}, err
	}
	plugin, hasSuffix := strings.CutSuffix(input.Plugin, ".so")
	if !hasSuffix {
		return startupFeature{}, errors.New("VPP startup plugin must name a .so file")
	}
	if err := naming.ValidateNodeName("VPP startup plugin", plugin, 127); err != nil {
		return startupFeature{}, err
	}
	if err := validateStartupSection(input.Section, input.Flags); err != nil {
		return startupFeature{}, err
	}
	if input.Enabled == nil {
		return startupFeature{}, errors.New("VPP startup feature has no configuration predicate")
	}
	for _, flag := range input.Flags {
		if err := naming.ValidateNodeName("VPP startup flag", flag, 127); err != nil {
			return startupFeature{}, err
		}
	}
	for _, root := range input.ConfigReads {
		if err := naming.ValidateNodeName("VPP startup read root", root, 63); err != nil {
			return startupFeature{}, err
		}
		if root == componentVPP {
			return startupFeature{}, errors.New("a VPP startup feature must not mark VPP's owned root as read-only")
		}
	}
	runtime, err := newStartupRuntime(input.Runtime)
	if err != nil {
		return startupFeature{}, err
	}
	linkHold, err := cloneStartupLinkHold(input.LinkHold)
	if err != nil {
		return startupFeature{}, err
	}
	return startupFeature{
		name: name, plugin: input.Plugin, section: input.Section,
		flags: slices.Clone(input.Flags), reads: slices.Clone(input.ConfigReads), enabled: input.Enabled,
		runtime: runtime, holdsLinks: linkHold != nil, linkHold: linkHold, neededBy: input.NeededBy,
	}, nil
}

func cloneStartupLinkHold(input *StartupLinkHold) (*StartupLinkHold, error) {
	if input == nil {
		return nil, nil //nolint:nilnil // An omitted optional declaration holds no links.
	}
	if input.BindDenyACL == nil {
		return nil, errors.New("VPP startup link hold has no BindDenyACL callback")
	}
	if input.RemoveDenyACL == nil {
		return nil, errors.New("VPP startup link hold has no RemoveDenyACL callback")
	}
	if input.SweepDenyACLs == nil {
		return nil, errors.New("VPP startup link hold has no SweepDenyACLs callback")
	}
	copied := *input
	return &copied, nil
}

// validateStartupSection accepts a feature with no section, and refuses one
// that names no section but declares flags to write in it.
func validateStartupSection(section string, flags []string) error {
	if section != "" {
		return naming.ValidateNodeName("VPP startup section", section, 63)
	}
	if len(flags) != 0 {
		return errors.New("a VPP startup feature with flags must name the section that holds them")
	}
	return nil
}

// StartupFeatureAPI is one registered feature's declaration, as a check over
// the registered features reads it: the plugin the feature loads, the binary API
// messages it requires of that plugin, and who VPP must not run without it for.
type StartupFeatureAPI struct {
	Name     string
	Plugin   string
	Messages []string
	NeededBy string
}

// RegisteredStartupFeatures answers every registered feature in name order.
// The answer is the caller's own copy. A feature with no Runtime declaration
// answers no messages. Safe for concurrent use.
func RegisteredStartupFeatures() []StartupFeatureAPI {
	features := startupFeatures.snapshot()
	declared := make([]StartupFeatureAPI, 0, len(features))
	for _, feature := range features {
		entry := StartupFeatureAPI{Name: feature.name, Plugin: feature.plugin, NeededBy: feature.neededBy}
		if feature.runtime != nil {
			for _, message := range feature.runtime.messages {
				entry.Messages = append(entry.Messages, message.GetMessageName())
			}
		}
		declared = append(declared, entry)
	}
	return declared
}

func (r *startupFeatureRegistry) snapshot() []startupFeature {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.features))
	for name := range r.features {
		names = append(names, name)
	}
	slices.Sort(names)
	features := make([]startupFeature, 0, len(names))
	for _, name := range names {
		features = append(features, r.features[name])
	}
	return features
}

func (r *startupFeatureRegistry) linkHolders() []StartupLinkHold {
	features := r.snapshot()
	var holders []StartupLinkHold
	for _, feature := range features {
		if feature.linkHold != nil {
			holders = append(holders, *feature.linkHold)
		}
	}
	return holders
}

// HoldsLinks reports whether any selected startup feature declares that VPP
// links wait for it before going admin up.
func (s *VPPSettings) HoldsLinks() bool {
	if s == nil {
		return false
	}
	for _, feature := range s.startup {
		if feature.holdsLinks {
			return true
		}
	}
	return false
}

// startupConfigRoots derives the SDK delivery declaration from the same
// registrations that extend the in-process plugin's ConfigReads.
func startupConfigRoots() []string {
	roots := []string{componentVPP}
	for _, feature := range startupFeatures.snapshot() {
		for _, root := range feature.reads {
			if !slices.Contains(roots, root) {
				roots = append(roots, root)
			}
		}
	}
	return roots
}

// ParseConfigSections reads the delivered VPP root and every registered
// startup feature from one candidate. The returned settings own their selected
// declarations. Callers MUST validate them before starting the manager.
func ParseConfigSections(sections []sdk.ConfigSection) (*VPPSettings, error) {
	settings, err := parseStartupSections(sections, startupFeatures.snapshot())
	if err != nil {
		if _, ok := errors.AsType[*opererr.Error](err); ok {
			return nil, err
		}
		return nil, opererr.Wrap(err, "VPP startup requirements cannot be configured",
			"The selected forwarding features must have complete startup settings before VPP starts.", "ze doctor")
	}
	return settings, nil
}

// StartupRuntime declares the loaded plugin's binary APIs. RegisterStartupFeature
// captures message names, CRCs and types immediately; it never retains the
// caller's message objects. Generated typed-nil messages are valid declarations.
// Code MUST have diagnostic metadata registered by the feature's own package.
type StartupRuntime struct {
	Messages []api.Message
	Code     string
	Fix      string
}

func parseStartupSections(sections []sdk.ConfigSection, features []startupFeature) (*VPPSettings, error) {
	settings := &VPPSettings{Enabled: false}
	roots := make(map[string]any, len(sections))
	for _, section := range sections {
		if section.Root == componentVPP {
			written, err := hasRootJSON(section.Data)
			if err != nil {
				return nil, fmt.Errorf("vpp: parse wrapped config: %w", err)
			}
			// A commit that removes the vpp block sends its root empty: no VPP is wanted.
			if !written {
				continue
			}
			parsed, err := ParseConfigSection(section.Data)
			if err != nil {
				return nil, err
			}
			settings = parsed
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
			return nil, err
		}
		for name, value := range data {
			if _, exists := roots[name]; exists {
				return nil, fmt.Errorf("VPP received duplicate configuration root %q", name)
			}
			roots[name] = value
		}
	}
	tree, err := config.TreeFromPluginMap(roots)
	if err != nil {
		return nil, err
	}
	for _, feature := range features {
		enabled, err := feature.enabled(tree)
		if err != nil {
			return nil, err
		}
		if enabled {
			// Selection callbacks and deny-ACL hooks belong to the registry.
			// Installed settings retain only immutable facts so equal
			// candidates compare equal.
			feature.enabled = nil
			feature.linkHold = nil
			settings.startup = append(settings.startup, feature)
		}
	}
	return settings, nil
}
