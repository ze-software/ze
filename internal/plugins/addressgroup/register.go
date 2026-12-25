// Design: docs/architecture/address-group-owner.md -- address-group plugin registration, autoload needs, and state grants
// Related: register_cmd.go -- daemon-side command forwarders, completion, and ValueKind
// Related: register_shapes.go -- in-core answer shape declarations
// Related: owner.go -- single-worker plugin lifecycle

package addressgroup

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/statestore"
	addressgroupyang "github.com/ze-software/ze/internal/plugins/addressgroup/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func addressGroupSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: "resolve:dns"},
		{Message: policygroup.NoticeNamespace + ":" + policygroup.EventDatasetStored},
		{Message: "cli:" + clearBarrierCommand},
	}
}

func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:  cmdShowAddressGroup,
			Shape: rpc.AnswerTypeTable,
			Columns: []string{
				leafName, fieldSource, "members-ipv4", "members-ipv6",
				"fetched-at", "validated-at", "last-outcome", "next-attempt",
				"stale-since", "unparsed-lines", "first-bad-line",
			},
			AddressFields:   []string{familyLabelV4, familyLabelV6, "addresses"},
			DefaultSelector: leafName,
		},
		{Name: cmdUpdateAddressGroup},
		{Name: cmdClearAddressGroup},
	}
}

func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowAddressGroup,
			Name:        pipeOpLimit,
			Description: "Narrow sourced policy address groups by group name",
			Argument:    pipeArgText,
			Keys:        []string{leafName},
			KeyValues:   []rpc.KeyValueDecl{{Key: leafName, Kind: valueKindAddressGroup}},
		},
	}
}

func init() {
	if err := policygroup.RegisterSourceWithIdentity(sourceKindURL, resolveStoredSource, urlSourceIdentity); err != nil {
		panic("BUG: address-group: register url source failed: " + err.Error())
	}
	if err := policygroup.RegisterSourceWithIdentity(sourceKindDNS, resolveStoredSource, dnsSourceIdentity); err != nil {
		panic("BUG: address-group: register dns source failed: " + err.Error())
	}
	if err := policygroup.RegisterSourceWithSectionsIdentity(sourceKindCountry, resolveStoredSource, countrySourceIdentity); err != nil {
		panic("BUG: address-group: register country source failed: " + err.Error())
	}
	// A consumer that registers after this point receives the root from its own
	// init() (policygroup.RegisterExtraConfigReader).
	for _, reader := range policygroup.RegisterExtraConfigRead(configPathSystemRIR) {
		if err := registry.AddConfigRead(reader, configPathSystemRIR); err != nil {
			panic("BUG: address-group: add extra config read failed: " + err.Error())
		}
		if err := storage.AddRestoreInputSelectorRoot(reader, configPathSystemRIR); err != nil {
			panic("BUG: address-group: add extra restore input selector root failed: " + err.Error())
		}
	}

	configyang.RegisterSuggestion(isoCountryValidatorName, isoCountryCodeList, describeISOCountryCode)
	if err := config.RegisterEntryTreeValidator(
		"address-group-country",
		policy.RootName+"/"+leafAddressGroup+"[*]",
		validateCountryAddressGroupEntry,
	); err != nil {
		panic("BUG: address-group: register country entry validator failed: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "address-group-url-source-address",
		Path:    policy.RootName + "/" + leafAddressGroup + "[*]",
		Service: "policy address-group",
		Feature: "a URL-sourced policy address group",
		Effect:  "keeps the group defined without downloading its URL list",
		Target:  urlSourceTarget,
		Required: func(node *config.Tree, _ string) bool {
			u, _ := node.Get(sourceKindURL)
			return u != ""
		},
	}); err != nil {
		panic("BUG: address-group: register url source-address failed: " + err.Error())
	}
	if err := config.RegisterEntryTreeValidator(
		"address-group-rir-source",
		configPathSystemRIR+"/"+leafDelegationSource+"[*]",
		validateRIRDelegationSourceEntry,
	); err != nil {
		panic("BUG: address-group: register rir delegation-source validator failed: " + err.Error())
	}
	if err := config.RegisterCandidateVerifier(
		"address-group-country-rir",
		verifyCountryGroupsHaveAllRIRSources,
	); err != nil {
		panic("BUG: address-group: register country RIR candidate verifier failed: " + err.Error())
	}

	statestore.RegisterPluginKeys(
		policygroup.OwnerPlugin,
		zefs.KeyAddressGroupDataset,
		zefs.KeyAddressGroupSet,
		zefs.KeyAddressGroupGeneration,
		zefs.KeyAddressGroupDNS,
		zefs.KeyAddressGroupHistory,
		zefs.KeyAddressGroupRIRChunk,
		zefs.KeyAddressGroupRIRManifest,
	)

	if err := transaction.RegisterFilterRestoreConfigRoot(policygroup.OwnerPlugin, policy.RootName); err != nil {
		panic("BUG: address-group: restore config root registration failed: " + err.Error())
	}
	if err := storage.RegisterRestoreInputSelector(
		policygroup.OwnerPlugin,
		[]string{policy.RootName, configPathSystemRIR},
		selectAddressGroupRestoreInputs,
	); err != nil {
		panic("BUG: address-group: restore selector registration failed: " + err.Error())
	}
	if err := storage.RegisterRestoreInputPublisher(policygroup.OwnerPlugin, prepareRestoreAddressGroupInputs); err != nil {
		panic("BUG: address-group: restore publisher registration failed: " + err.Error())
	}

	registerAddressGroupDoctor()

	reg := registry.Registration{
		Name:             policygroup.OwnerPlugin,
		Description:      "Sourced policy address-group owner: fetches URL lists, resolves DNS names, imports RIR country tables, and persists datasets for consumers",
		Features:         "yang",
		YANG:             addressgroupyang.ZeAddressGroupConf,
		ConfigRoots:      []string{configPathSystem},
		ConfigReads:      []string{policy.RootName, configPathSystemRIR},
		Sends:            addressGroupSends(),
		RunEngine:        runAddressGroup,
		Commands:         commandDecls(),
		Pipes:            pipeDecls(),
		ConfigureMetrics: setMetricsRegistry,
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return addressgroupyang.ZeAddressGroupConf.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: address-group: plugin registration failed: " + err.Error())
	}

	// Live-source-only autoload: static cidr-only or placeholder policy
	// address-group configs never start address-group, while any url, dns, or
	// country group auto-loads it on boot and reload even without firewall or
	// system address-group blocks.
	if err := registry.AddConfigNeed(policy.PluginName, registry.ConfigNeed{
		Path:      []string{policy.RootName, leafAddressGroup, registry.AnyEntry, sourceKindURL},
		Value:     registry.AnyValue,
		Providers: []string{policygroup.OwnerPlugin},
	}); err != nil {
		panic("BUG: address-group: register url config need failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(policy.PluginName, registry.ConfigNeed{
		Path:      []string{policy.RootName, leafAddressGroup, registry.AnyEntry, sourceKindDNS},
		Value:     registry.AnyValue,
		Providers: []string{policygroup.OwnerPlugin},
	}); err != nil {
		panic("BUG: address-group: register dns config need failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(policy.PluginName, registry.ConfigNeed{
		Path:      []string{policy.RootName, leafAddressGroup, registry.AnyEntry, sourceKindCountry},
		Value:     registry.AnyValue,
		Providers: []string{policygroup.OwnerPlugin},
	}); err != nil {
		panic("BUG: address-group: register country config need failed: " + err.Error())
	}
}

func registerAddressGroupDoctor() {
	for _, meta := range addressGroupDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: address-group: diagnostic code registration failed (" + meta.Code + "): " + err.Error())
		}
	}
	for _, event := range []diagnostic.EventCode{
		{Code: codeAddressGroupUnreadable},
		{Code: codeAddressGroupUnsaved},
		{Code: codeAddressGroupChangeLog},
		{Code: codeAddressGroupFetchFailed},
		{Code: codeAddressGroupOversize},
	} {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: address-group: event code registration failed (" + event.Code + "): " + err.Error())
		}
	}
	check := diagnostic.DoctorCheck{
		Name:         postConfigCheckName,
		Phase:        diagnostic.DoctorPhasePostConfig,
		Component:    policygroup.OwnerPlugin,
		Dependencies: []string{"config-tree"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			codeAddressGroupStale,
			codeAddressGroupNoData,
			codeAddressGroupUnreadable,
		},
		Check: checkAddressGroupData,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: address-group: doctor check registration failed: " + err.Error())
	}
}
