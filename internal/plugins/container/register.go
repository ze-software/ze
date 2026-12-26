// Design: docs/architecture/container/runtime.md -- plugin registration, the config root and the command proxy
// Related: container.go -- the engine entry and the command this file proxies
// Related: config.go -- the rule set this file names as the static verifier
// Related: register_initrole_linux.go -- the early role a container's init takes
//
// Registration is the plugin's whole coupling to ze: an init() that hands the
// registry a Registration, plus the generated blank imports. A build without
// the ze_container tag links none of this, so the container keyword, the
// command and the init role are all absent from it.
package container

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	containeryang "github.com/ze-software/ze/internal/plugins/container/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func containerSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventDefault},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventClearSourceDefaults},
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType},
		{Message: "cli:show firewall applied-destinations"},
	}
}

func containerReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotEventType},
	}
}

//nolint:gochecknoinits // registration: the plugin is discovered through the registry, never imported by name
func init() {
	registerContainer()
}

// registerContainer registers the command proxy and the plugin.
func registerContainer() {
	registerContainerDiagnosticCodes()
	statestore.RegisterPluginKeys(pluginName, zefs.KeyContainerState)

	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "container-registry-source-address",
		Path:    "container/registry[*]",
		Service: "container registry",
		Feature: "the container image registry client",
		Effect:  "keeps this registry entry without contacting it",
		Target:  func(_ *config.Tree, key string) string { return key },
	}); err != nil {
		panic("BUG: container: registry source-address registration failed: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "container-registry-mirror-source-address",
		Path:    "container/registry[*]/mirror",
		Service: "container registry mirror",
		Feature: "the container image registry mirror client",
		Effect:  "skips this mirror and queries the registry from its own source-address",
		Target: func(node *config.Tree, _ string) string {
			addr, _ := node.Get("address")
			return addr
		},
	}); err != nil {
		panic("BUG: container: registry mirror source-address registration failed: " + err.Error())
	}

	// Each YANG command node binds a wire method, and its proxy forwards it
	// to this plugin's process, internal or forked.
	plugindispatch.RegisterRPCs(append([]plugindispatch.RPCRegistration{
		{WireMethod: wireRequestRestart, Handler: forwardLeaves(cmdRequestRestart, leafName), PluginCommand: cmdRequestRestart, Complete: completeContainerName},
		{WireMethod: wireRequestShell, Handler: forwardShell, PluginCommand: cmdRequestShell, Complete: completeContainerName},
		{WireMethod: wireShowSessionList, Handler: forwardToPlugin(cmdShowSessionList), PluginCommand: cmdShowSessionList},
		{WireMethod: wireDeleteSession, Handler: forwardLeaves(cmdDeleteSession, leafID), PluginCommand: cmdDeleteSession},
		listCommandRPC(),
		logCommandRPC(),
	}, imageCommandRPCs()...)...)
	if err := plugindispatch.RegisterPluginInteractiveProxy(pluginName, cmdRequestShell, plugindispatch.InteractiveOneShotBounded); err != nil {
		panic("BUG: container: interactive shell proxy registration failed: " + err.Error())
	}

	reg := registry.Registration{
		Name:        pluginName,
		Description: "OCI containers run by ze: confined, limited, supervised and removed without a trace",
		Features:    "yang",
		YANG:        containeryang.ZeContainerConf,
		// The plugin owns the container root, so a config that holds it loads
		// the plugin and a config without it does not.
		ConfigRoots: []string{configRoot},
		// The sysctl plugin writes the kernel tunable a container's network
		// namespace needs (tunables.go), so it is running before a start.
		Dependencies: []string{"sysctl"},
		// The network package asks the interface and firewall components for
		// bridges, links and tables when the plugin starts, so the plugin
		// starts after them when they are loaded. StartAfter loads neither: a
		// config with no container network needs neither component.
		StartAfter: []string{"interface", "firewall"},
		Receives:   containerReceives(),
		Sends:      containerSends(),
		RunEngine:  runContainerEngine,
		Commands:   commandDecls(),
		Pipes:      containerPipeDecls(),
		// `ze config validate` never calls a live verify callback. The static
		// verifier is the same rule set the reload's verify and the boot
		// configure run, so what validate accepts is what starts.
		InProcessConfigVerifier: verifyContainerSections,
		ConfigureMetrics: func(reg metrics.Registry) {
			bindMetrics(reg)
		},
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: container: registration failed: " + err.Error())
	}
}

// RegisterSiblingConfigRead makes the plugin receive the config root root
// beside its own, so a sibling's parse reads it: the network package reads
// the interface and firewall roots. A read root never loads the plugin. It
// MUST be called from a package init function. A refusal of the registry is a
// Ze defect and panics.
func RegisterSiblingConfigRead(root string) {
	if err := registry.AddConfigRead(pluginName, root); err != nil {
		panic("BUG: container config read " + root + ": " + err.Error())
	}
}

// registerContainerDiagnosticCodes publishes the doctor codes this plugin owns
// (doctor.go for the runtime, doctor_store.go for the image store), so `ze
// show diagnostic <code>` explains them, then declares the store's event
// codes, which need their explanations first. They register from here and
// never from the always-on code table: a build without the plugin then holds
// none of them.
func registerContainerDiagnosticCodes() {
	for _, table := range [][]diagnostic.CodeMeta{containerDiagnosticCodes, storeDiagnosticCodes} {
		for _, meta := range table {
			if err := diagnostic.Register(meta); err != nil {
				panic("BUG: container: diagnostic code " + meta.Code + " registration failed: " + err.Error())
			}
		}
	}
	if err := registerStoreEventCodes(); err != nil {
		panic("BUG: container: event code registration failed: " + err.Error())
	}
	if err := registerSpanningEventCodes(); err != nil {
		panic("BUG: container: spanning event code registration failed: " + err.Error())
	}
}

// verifyContainerSections is the side-effect-free verifier the engine calls
// at `ze config validate` and at commit. It runs parseContainerSections plus
// the V-11 host privilege check so non-root validation refuses enabled
// containers and names the user it judged.
func verifyContainerSections(sections []sdk.ConfigSection) error {
	_, _, err := parseContainerSectionsWithPrivilege(sections)
	return err
}
