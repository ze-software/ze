// Design: docs/architecture/irr-owner.md -- the irr plugin registration and its state grants

package irr

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/statestore"
	irryang "github.com/ze-software/ze/internal/plugins/irr/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

func irrSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: store.NoticeNamespace + ":" + store.EventDatasetStored},
	}
}

func irrReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: store.NoticeNamespace + ":" + store.EventInterestChanged},
	}
}

func init() {
	if err := transaction.RegisterFilterRestoreConfigRoot(pluginName, configRootSystem); err != nil {
		panic("BUG: irr: restore operation registration failed: " + err.Error())
	}
	// The owner is the only writer of the datasets, the AS-SET pointers, the
	// ASN bindings and the generation counter. Each consumer writes only its
	// own interest key, granted in the consumer's register.go; the owner reads
	// every consumer's interest key and writes none.
	statestore.RegisterPluginKeys(pluginName,
		zefs.KeyIRRDataset, zefs.KeyIRRSet, zefs.KeyIRRASN, zefs.KeyIRRGeneration)
	if err := storage.RegisterRestoreInputPublisher(pluginName, prepareRestoreIRRInputs); err != nil {
		panic("BUG: irr: restore publisher registration failed: " + err.Error())
	}
	statestore.RegisterPluginReadKeys(pluginName, zefs.KeyIRRInterest)
	// The owner converts each list firewall-irr stored before it existed, and
	// removes the old key once converted (legacy.go).
	statestore.RegisterPluginKeys(pluginName, zefs.KeyIRRPrefixCache)
	for _, meta := range irrDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: irr: diagnostic code " + meta.Code + " registration failed: " + err.Error())
		}
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "system-irr-source-address",
		Path:                    configPathIRR,
		Service:                 "system irr",
		Feature:                 "the IRR client",
		Effect:                  "keeps stored IRR lists enforced without contacting any whois server",
		SupportsNetworkInstance: true,
		Target: func(node *config.Tree, _ string) string {
			srv, _ := node.Get(fieldServer)
			return srv
		},
		Required: func(node *config.Tree, _ string) bool {
			srv, _ := node.Get(fieldServer)
			return srv != ""
		},
	}); err != nil {
		panic("BUG: irr: source-address registration failed: " + err.Error())
	}
	if err := config.RegisterClosedBlock(configPathIRR+"/server", "system irr", "keeps stored IRR lists enforced without contacting any whois server"); err != nil {
		panic("BUG: irr: server closed block registration failed: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("system-irr-server", configPathIRR+"/server", validateIRRServerTree); err != nil {
		panic("BUG: irr: server validator registration failed: " + err.Error())
	}

	reg := registry.Registration{
		Name:        pluginName,
		Description: "IRR data owner: fetches, schedules and stores the IRR prefix lists every consumer enforces",
		Features:    "yang",
		YANG:        irryang.ZeIrrConf,
		ConfigRoots: []string{configPathIRR},
		Sends:       irrSends(),
		Receives:    irrReceives(),
		RunEngine:   runIRR,
		Commands:    commandDecls(),
		// The owner is the only IRR fetcher, so it registers the IRR refresh
		// metrics (metrics.go).
		ConfigureMetrics: setMetricsRegistry,
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return irryang.ZeIrrConf.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: irr: registration failed: " + err.Error())
	}
}
