package llnh

import (
	llnhyang "github.com/ze-software/ze/internal/component/bgp/plugins/llnh/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// The BGP daemon appears twice under one spelling: as the config subtree this
// plugin reads, and as the plugin it depends on. Each meaning gets its name.
const (
	llnhPluginName = "bgp-llnh"
	configRootBGP  = "bgp"
	pluginNameBGP  = "bgp"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-llnh when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

func init() {
	reg := registry.Registration{
		Name:            llnhPluginName,
		Description:     "Link-Local Next-Hop capability plugin",
		SupportsCapa:    true,
		Features:        "capa yang",
		ConfigRoots:     []string{configRootBGP, instanceRootBGP},
		Dependencies:    []string{pluginNameBGP},
		YANG:            llnhyang.ZeLinkLocalNexthop,
		CapabilityCodes: []uint8{77},
		// A peer enabling capability 77 with no `session > link-local` address
		// is REFUSED, and the refusal stops ze: running would negotiate a
		// capability whose Link-Local Ze then never sends
		// (refuseLinkLocalCapabilityWithoutAddress, llnh.go).
		FatalOnConfigError: true,
		RunEngine:          runLLNHPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLLNHLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = getLLNHYANG
		cfg.ConfigLogger = func(level string) {
			setLLNHLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.RunCLIDecode = runLLNHCLIDecode
		cfg.RunDecode = runLLNHDecodeMode
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: llnh: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{llnhPluginName},
	}); err != nil {
		panic("BUG: llnh: config need of the network instances: " + err.Error())
	}
}
