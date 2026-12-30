// Design: docs/architecture/cli/command-namespacing.md -- network-instance plugin registration
// Related: validate.go -- the config tree validator registered here
// Related: listener_address.go -- the check of the listener entries registered here
// Related: reference.go -- the reference source registered here
// Related: cmd_show.go -- the command registered here
// Related: dataplane.go -- the data plane declared here

package networkinstance

import (
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	niyang "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const pluginName = "network-instance"

func init() {
	yang.RegisterReferenceSource(referenceSourceName, networkInstanceReference)

	// Before the validator below, whose last step refuses every named instance on
	// a system other than Linux: the entry is wrong on Linux too.
	if err := config.RegisterLocatedTreeValidator(listenerAddressCheck, refuseListenerAddresses); err != nil {
		panic("BUG: network-instance: listener address validator registration failed: " + err.Error())
	}

	// The validator is not scoped, so a start refuses a config it refuses. A
	// scoped one would let the start drop the block and run without it.
	if err := config.RegisterTreeValidator(pluginName, validateNetworkInstanceTree); err != nil {
		panic("BUG: network-instance: tree validator registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeConfigNetworkInstance,
		Title: "Network instance refused",
		Description: "The config declares a network instance that Ze refuses. The finding names the instance, the reason " +
			"and the command that corrects it: a reserved name, a name an interface has, a table or an interface that " +
			"two instances use, or an interface that a feature of the default instance also uses. It also stands for a " +
			"listener entry that names an instance the config does not declare or one its service cannot listen in, that " +
			"has an address of another instance, or that is in a named instance with a loopback address or on VPP. A " +
			"correct instance on a " +
			"system that is not Linux has the code " + codeConfigOtherSystem + ".",
		Examples: []string{"ze show config validation ze.conf '|' json", "ze show diagnostic " + codeConfigNetworkInstance},
	}); err != nil {
		panic("BUG: network-instance: diagnostic code registration failed: " + err.Error())
	}

	// The names a command can be typed for (`show network instance red rib`).
	command.RegisterNetworkInstances(runningInstances)

	command.RegisterChildBoundary(cmdShowNetworkInstance)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    wireShowNetworkInstance,
			Handler:       forwardShowNetworkInstance,
			PluginCommand: cmdShowNetworkInstance,
			Complete:      completeInstanceName,
		},
	)

	// The tree validator above is the one config check. An
	// InProcessConfigVerifier would report each refusal a second time.
	reg := registry.Registration{
		Name:        pluginName,
		Description: "Network instance names, kernel tables and interfaces",
		Features:    "yang",
		YANG:        niyang.ZeNetworkInstanceConf,
		ConfigRoots: []string{ni.ConfigRoot},
		// The interface component makes the VRF device of each instance.
		Dependencies:         []string{interfaceSection},
		OptionalDependencies: []string{"firewall"},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{ni.ConfigRoot, ni.InstanceListKey},
			Value:     registry.AnyValue,
			Providers: []string{"firewall"},
		}},
		// `show network instance` lists the interfaces of the default instance,
		// so a commit that changes only `interface` has to reach this plugin.
		ConfigReads:       []string{interfaceSection},
		DataPlaneFeatures: []registry.DataPlaneFeature{networkInstanceDataPlane()},
		BootHoldRoots:     []string{instanceConfigPath},
		Commands:          commandDecls(),
		Pipes:             pipeDecls(),
		RunEngine:         runNetworkInstancePlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		// Updates the daemon's in-process network-instance registry and reads
		// iface.GetBackend() for VPP table inspection.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: network-instance: registration failed: " + err.Error())
	}

	// A router with no `network` block does not run this plugin and still
	// answers its command, so the answer shape, the `| limit` keys and the
	// default selector are declared here as well as at Stage 1.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: network-instance: answer shapes: " + err.Error())
	}
	if err := command.RegisterDeclaredPipes(commandDecls(), pipeDecls()); err != nil {
		panic("BUG: network-instance: pipe operations: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: network-instance: default selector: " + err.Error())
	}
}

// runningInstances answers the instances of the running configuration, the
// default one first. Safe for concurrent use.
func runningInstances() []command.NetworkInstance {
	held := ni.GetRegistry().Instances()
	instances := make([]command.NetworkInstance, 0, len(held))
	for i := range held {
		instances = append(instances, command.NetworkInstance{Name: held[i].Name, TableID: held[i].TableID})
	}
	return instances
}

// completeInstanceName answers the names of the network instances for the one
// argument of `show network instance`. Every surface that completes an instance
// name asks for this argument, so the right to run the command is the right to
// see the names. Safe for concurrent use.
func completeInstanceName(_ plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	if len(completed) > 0 {
		return nil
	}
	known := command.NetworkInstances()
	names := make([]plugindispatch.Completion, 0, len(known))
	for i := range known {
		names = append(names, plugindispatch.Completion{Value: known[i].Name, ShortHelp: "Network instance"})
	}
	return names
}

// parseNetworkInstanceSections reads the `network` and `interface` sections of
// one delivery. The engine delivers both when either changed.
func parseNetworkInstanceSections(sections []sdk.ConfigSection) (instanceView, bool, error) {
	delivered := make(map[string]any)
	found := false
	for _, section := range sections {
		if !slices.Contains([]string{ni.ConfigRoot, interfaceSection}, section.Root) {
			continue
		}
		found = true
		var data map[string]any
		if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
			return instanceView{}, true, fmt.Errorf("unmarshal %s config: %w", section.Root, err)
		}
		// A root the config no longer holds arrives as an empty object.
		if value, present := data[section.Root]; present {
			delivered[section.Root] = value
		}
	}
	if !found {
		return instanceView{}, false, nil
	}
	instances, err := ni.ParseMap(delivered)
	if err != nil {
		return instanceView{}, true, err
	}
	view, err := newInstanceView(instances, delivered)
	return view, true, err
}

func runNetworkInstancePlugin(conn net.Conn) int {
	logger().Debug("network-instance plugin starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	if !p.IsInternal() {
		logger().Error("plugin 'network-instance' cannot run as a process of its own",
			"code", diagnostic.CodeDoctorPluginExternalUnsupported,
			"reason", "it updates the daemon's in-process network-instance registry and reads iface.GetBackend() for VPP table inspection",
			"fix", "bus { endpoint "+pluginName+" { internal "+pluginName+"; } }")
		return 1
	}

	var running atomic.Pointer[instanceView]
	running.Store(&instanceView{})
	// install publishes the instances of an accepted config in this process.
	install := func(view instanceView) error {
		ni.SetRegistry(view.instances)
		running.Store(&view)
		logger().Info("network instances loaded", "named", len(view.instances.Named()))
		return nil
	}
	sdk.NewConfigTx(instanceView{}, parseNetworkInstanceSections, install).Register(p)

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, cmdName string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return running.Load().in(instance.Name).handleCommand(cmdName, pipe)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{ni.ConfigRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
	})
	if err != nil {
		logger().Error("network-instance plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}
	return 0
}
