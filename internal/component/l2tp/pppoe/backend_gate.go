// Design: docs/guide/pppoe.md -- access interfaces require a supported session backend.
// Related: yang/ze-pppoe-conf.yang -- the access-interface support declaration.

package pppoe

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/opererr"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

// validateBackendGate uses the interface backend selected by the original full
// tree and the installed provider registry. Global PPPoE settings remain usable
// when no access interface is configured. No factory or host probe runs here.
func validateBackendGate(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	access := tree.GetContainer(configRoot)
	if access == nil {
		return nil
	}
	if len(access.GetList("interface")) == 0 {
		return nil
	}
	backend, preferred, err := sessionBackendSelection(tree)
	if err != nil {
		return err
	}
	backendSpec, err := dataplane.LookupSessionDataplane(backend)
	if err == nil {
		return validateRateSupportGate(tree, backendSpec)
	}
	providers := dataplane.SessionDataplaneNames()
	fix := "ze doctor"
	if index := slices.Index(providers, preferred); index >= 0 {
		providers[0], providers[index] = providers[index], providers[0]
		fix = "set interface backend " + preferred
	}
	supported := strings.Join(providers, ", ")
	if len(providers) == 0 {
		supported = "none installed"
	}
	paths := make([]string, 0, len(access.GetList("interface")))
	for name := range access.GetList("interface") {
		paths = append(paths, "/pppoe/interface/"+name)
	}
	slices.Sort(paths)
	why := "This build has no PPPoE session data plane for the selected backend, so subscriber sessions cannot forward traffic."
	if backend == "vpp" {
		why += " Build Ze with ze_vpp to include the VPP PPPoE provider."
	}
	return opererr.New(fmt.Sprintf("%s cannot use interface backend %q (supported: %s)", strings.Join(paths, ", "), backend, supported), why, fix)
}

// ConfiguredSessionBackendName reads the original candidate's interface
// backend, or its declared schema default. It never reads the active backend
// or opens a session. Safe for concurrent use with an immutable candidate.
func ConfiguredSessionBackendName(tree *config.Tree) (string, error) {
	backend, _, err := sessionBackendSelection(tree)
	return backend, err
}

func sessionBackendSelection(tree *config.Tree) (string, string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return "", "", backendSchemaError(err)
	}
	node, err := schema.Lookup("interface/backend")
	if err != nil {
		return "", "", backendSchemaError(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		return "", "", backendSchemaError(errors.New("interface/backend is not a schema leaf"))
	}
	if leaf.Default == "" {
		return "", "", backendSchemaError(errors.New("interface/backend has no schema default"))
	}
	backend := leaf.Default
	if tree != nil {
		if interfaces := tree.GetContainer("interface"); interfaces != nil {
			if explicit, present := interfaces.Get("backend"); present {
				backend = explicit
			}
		}
	}
	return backend, leaf.Default, nil
}

// backendSchemaError refuses a build without the declarations needed to check
// the candidate, rather than silently accepting a backend it cannot verify.
func backendSchemaError(cause error) error {
	return opererr.Wrap(cause, "PPPoE backend configuration schema is unavailable",
		"The candidate cannot be checked for PPPoE session support",
		"Install a Ze build containing the interface and PPPoE YANG modules, then restart Ze")
}

// validateRateSupportGate verifies PPPoE policy shaper references on every
// backend and refuses modes that the selected PPPoE backend cannot enforce
// (VPP supports mode policer today; co-configured kernel L2TP shaper remains
// valid under AC-26).
func validateRateSupportGate(tree *config.Tree, backend dataplane.Backend) error {
	if tree == nil {
		return nil
	}
	policies := map[string]coreshaper.Policy{}
	if polTree := tree.GetContainer("policy"); polTree != nil {
		parsed, err := coreshaper.ParsePoliciesMap(polTree.ToMap(), traffic.ParseRateBps)
		if err != nil {
			return err
		}
		policies = parsed
	}
	pppoeTree := tree.GetContainer(configRoot)
	if pppoeTree == nil {
		return nil
	}
	pppoeMap := pppoeTree.ToMap()
	var pppoeRef string
	if rawRef, present := pppoeMap["shaper"]; present {
		ref, ok := rawRef.(string)
		if !ok {
			return fmt.Errorf("/pppoe/shaper must be a policy name string, got %T", rawRef)
		}
		if ref == coreshaper.NoneRef {
			return opererr.New(
				`/pppoe/shaper cannot be "none"`,
				`"none" is only valid under pppoe interface <name> to opt out of a transport default; delete pppoe shaper instead`,
				"delete pppoe shaper",
			)
		}
		pppoeRef = ref
	}
	if _, pol, configured, err := coreshaper.ResolveReference(policies, pppoeRef, ""); err != nil {
		return err
	} else if configured {
		if err := validatePPPoEPolicyMode(backend, "/pppoe/shaper", pppoeRef, pol); err != nil {
			return err
		}
	}

	ifEntries := pppoeTree.GetList("interface")
	if len(ifEntries) == 0 {
		return nil
	}
	ifNames := make([]string, 0, len(ifEntries))
	for ifName := range ifEntries {
		ifNames = append(ifNames, ifName)
	}
	slices.Sort(ifNames)
	for _, ifName := range ifNames {
		ifBody := ifEntries[ifName]
		if ifBody == nil {
			continue
		}
		var ifaceRef string
		if rawRef, present := ifBody.ToMap()["shaper"]; present {
			ref, ok := rawRef.(string)
			if !ok {
				return fmt.Errorf("/pppoe/interface/%s/shaper must be a policy name string, got %T", ifName, rawRef)
			}
			ifaceRef = ref
		}
		name, pol, configured, err := coreshaper.ResolveReference(policies, pppoeRef, ifaceRef)
		if err != nil {
			return fmt.Errorf("/pppoe/interface/%s/shaper: %w", ifName, err)
		}
		if configured {
			if err := validatePPPoEPolicyMode(backend, "/pppoe/interface/"+ifName+"/shaper", name, pol); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePPPoEPolicyMode(backend dataplane.Backend, path, policyName string, pol coreshaper.Policy) error {
	if backend == nil {
		return nil
	}
	if backend.SupportsKernelTC() {
		return nil
	}
	if pol.Mode == coreshaper.ModePolicer {
		return nil
	}
	return opererr.New(
		path+" cannot use policy shaper "+strconv.Quote(policyName)+" (mode "+pol.Mode.String()+") on interface backend "+strconv.Quote(backend.Name()),
		"The VPP PPPoE data plane enforces subscriber rates with per-session policers rather than Linux TBF/HTB queueing disciplines until VPP subscriber shaping lands.",
		"set policy shaper "+policyName+" mode policer",
	)
}
