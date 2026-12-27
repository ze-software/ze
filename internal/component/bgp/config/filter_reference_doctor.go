// Design: docs/architecture/config/syntax.md -- BGP filter chain references
// Overview: peers.go -- filterInstanceName and the policy registry lookup this check mirrors
// Related: register.go -- the doctor-check registration from init()
// Related: bfd_strict_doctor.go -- the sibling readiness check this package owns
//
// A filter chain that names a policy the configuration never defines.
//
// The reference resolves at peer build time, where an unknown name leaves the
// chain short of the filter the operator asked for. This check answers the same
// question from the tree alone, before the daemon starts, so the operator reads
// the name they typed rather than a silently shorter chain.
//
// It lives here because the names it judges are BGP policy names, and because
// filterInstanceName -- the rule that strips a reference's prefix -- is
// declared in peers.go. Doctor held a second copy of that rule until this file
// moved the check onto the one declaration; the two had already drifted, the
// copy cutting at the LAST colon where this one cuts at the first.
package bgpconfig

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeFilterReferenceUndefined is raised when a filter chain names a policy
// that the policy root does not define. internal/core/diagnostic/codes.go declares
// it, so `ze show diagnostic doctor-config-reference` answers.
const codeFilterReferenceUndefined = "doctor-config-reference"

// filterReferenceDoctorCheck describes the check. register.go registers it.
//
// This check needs a parsed tree, not a successful load: the loader refuses
// undefined references before post-config checks can report them.
var filterReferenceDoctorCheck = diagnostic.DoctorCheck{
	Name:         "bgp-filter-references",
	Phase:        diagnostic.DoctorPhaseParsedConfig,
	Order:        842,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeFilterReferenceUndefined},
	Check:        checkFilterReferences,
}

// checkFilterReferences reports every filter chain entry, at any level, that
// names a policy the configuration does not define.
func checkFilterReferences(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}

	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}

	// The filter types (prefix-list, as-path-list, and the rest) augment the
	// policy root and carry the ze:filter marker, so the defined set is the
	// policy registry's instances, the same namespace the peer build reads.
	// An entry of an unmarked list (policy route) is not a filter.
	schema, err := config.YANGSchema()
	if err != nil {
		return []diagnostic.Diagnostic{filterRegistryDiagnostic(err)}
	}
	defined, err := policyRegistryOf(tree, schema)
	if err != nil {
		return []diagnostic.Diagnostic{filterRegistryDiagnostic(err)}
	}

	var diags []diagnostic.Diagnostic
	var tb, cfgTB textbuf.Buffer
	for _, block := range blocks {
		pathBase := doctorComponentBGP
		if block.Instance != "" {
			pathBase = "network/instance/" + block.Instance + "/bgp"
		}
		if filter := block.Tree.GetContainer("filter"); filter != nil {
			diags = append(diags, undefinedFilterRefs(filter, defined, pathBase+"/filter", block.OperatorPath, false)...)
		}

		for _, group := range block.Tree.GetListOrdered("group") {
			groupPath := tb.Reset().Str(pathBase).Str("/group/").Str(group.Key).Str("/filter").String()
			groupCfgPath := cfgTB.Reset().Str(block.OperatorPath).Str(" group ").Str(group.Key).String()
			dynamic := config.IsDynamicBGPGroup(group.Value.ToMap())
			if filter := group.Value.GetContainer("filter"); filter != nil {
				diags = append(diags, undefinedFilterRefs(filter, defined, groupPath, groupCfgPath, dynamic)...)
			}
			for _, peer := range group.Value.GetListOrdered("peer") {
				peerPath := tb.Reset().Str(pathBase).Str("/group/").Str(group.Key).Str("/peer/").Str(peer.Key).Str("/filter").String()
				peerCfgPath := cfgTB.Reset().Str(block.OperatorPath).Str(" group ").Str(group.Key).Str(" peer ").Str(peer.Key).String()
				if filter := peer.Value.GetContainer("filter"); filter != nil {
					diags = append(diags, undefinedFilterRefs(filter, defined, peerPath, peerCfgPath, false)...)
				}
			}
		}

		for _, peer := range block.Tree.GetListOrdered("peer") {
			peerPath := tb.Reset().Str(pathBase).Str("/peer/").Str(peer.Key).Str("/filter").String()
			peerCfgPath := cfgTB.Reset().Str(block.OperatorPath).Str(" peer ").Str(peer.Key).String()
			if filter := peer.Value.GetContainer("filter"); filter != nil {
				diags = append(diags, undefinedFilterRefs(filter, defined, peerPath, peerCfgPath, false)...)
			}
		}
	}

	return diags
}

// filterRegistryDiagnostic reports a policy root the check could not read, so
// the doctor never answers "no undefined reference" for a namespace it did not
// build.
func filterRegistryDiagnostic(err error) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     codeFilterReferenceUndefined,
		Severity: diagnostic.SeverityError,
		Message:  "policy: the filter namespace could not be built, so filter references were not checked: " + err.Error(),
		Fix:      "ze config validate <file>",
	}
}

// checkServedMember answers why nothing serves one chain member, nil when
// something does. It asks the functions config load asks, with two differences.
// It records no reference for a plugin's Stage 1, because the doctor loads no
// config. And it reports a name qualified by a filter type, or by a compiled-in
// plugin that serves policy instances, when no instance has that name, because
// no plugin will ever declare it.
//
// A reference to a plugin that is not compiled in is left to that plugin's
// start, as load leaves it. dynamic is true only for dynamic groups so
// templated variable references on bgp root and static peers are refused here
// just as config load refuses them.
func checkServedMember(defined *policy.Registry, ref policy.Ref, dynamic bool, attachment, location string) error {
	if builtin, err := validateBuiltinNextHopRef(ref, attachment, location); builtin {
		return err
	}
	if isTemplatedMember(ref.Name) {
		pluginFilter, err := checkTemplatedMember(defined, ref.Name, dynamic, location)
		if err != nil {
			return err
		}
		if !pluginFilter {
			return nil
		}
	}
	if _, ok := policyChainInstance(defined, ref, registry.FilterTypesMap()); ok {
		return nil
	}
	reference := ref.Name
	if alone, ok := defaultFilterRef(defined, ref.Name); ok {
		reference = alone
	}
	if pluginName, filter, qualified := strings.Cut(reference, ":"); qualified {
		if err := defined.ValidateName(reference, location); err != nil {
			return err
		}
		known, err := judgeKnownChainRef(defined, pluginName,
			externalChainRef{attachment: attachment, context: location, reference: ref.Name, filter: filter})
		if known {
			return err
		}
		if !defined.IsFilterType(pluginName) {
			if registry.LookupWithoutYANG(pluginName) == nil {
				return nil
			}
		}
	}
	name := filterInstanceName(ref.Name)
	if _, ok := defined.Lookup(name); ok {
		return nil
	}
	if defined.IsNonFilterEntry(name) {
		// A policy routing rule is defined, just not a filter: say so in the
		// words the load refusal uses.
		return defined.ValidateName(name, location)
	}
	if refusal := refusePluginAlone(ref.Name, location); refusal != nil {
		return refusal
	}
	return errors.New(location + ": references undefined filter '" + ref.Name + "'")
}

// undefinedFilterRefs reports the import and export entries of one chain that
// nothing serves (checkServedMember).
//
// It reads the structural member view, so a deactivated reference is judged
// too: a deactivated entry pointing at a name nothing defines is still wrong,
// and the operator meets it the moment they activate the line.
func undefinedFilterRefs(filter *config.Tree, defined *policy.Registry, path, configPath string, dynamic bool) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	var tb, chainTB textbuf.Buffer
	for _, direction := range []string{directionImport, directionExport} {
		chain := filter.GetContainer(direction)
		if chain == nil {
			continue
		}
		attachment := attachmentImportBGP
		if direction == directionExport {
			attachment = attachmentExport
		}
		location := tb.Reset().Str(path).Byte('/').Str(direction).Str("/filters").String()
		chainPath := chainTB.Reset().Str(configPath).Str(" filter ").Str(direction).Str(" filters").String()
		for _, ref := range policy.RefsFromMembers(chain.GetMultiValuesState("filters")) {
			err := checkServedMember(defined, ref, dynamic, attachment, location)
			if err == nil {
				continue
			}
			err = nameChainPath(err, chainPath)
			// Preserve exact operator-error wording and chain-scoped fix
			// (set .../delete ...) without appending generic undefined-filter text.
			if worded, ok := errors.AsType[*opererr.Error](err); ok {
				diags = append(diags, diagnostic.Diagnostic{
					Code:     codeFilterReferenceUndefined,
					Severity: diagnostic.SeverityError,
					Message:  worded.Problem() + "; " + worded.Why(),
					Fix:      worded.Fix(),
				})
				continue
			}
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeFilterReferenceUndefined,
				Severity: diagnostic.SeverityError,
				Message:  err.Error() + ". Correct the reference or define the intended filter in the policy configuration.",
				Fix:      "ze config edit <file>",
			})
		}
	}
	return diags
}
