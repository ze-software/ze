package softver

import (
	"bytes"

	softveryang "github.com/ze-software/ze/internal/component/bgp/plugins/softver/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	softverPluginName = "bgp-softver"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-softver when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

func init() {
	reg := registry.Registration{
		Name:            softverPluginName,
		Description:     "Software Version capability (code 75)",
		RFCs:            []string{"draft-abraitis-bgp-version-capability"},
		SupportsCapa:    true,
		Features:        "capa yang",
		ConfigRoots:     []string{configRootBGP, instanceRootBGP},
		Dependencies:    []string{configRootBGP},
		YANG:            softveryang.ZeSoftver,
		CapabilityCodes: []uint8{75},
		RunEngine:       RunSoftverPlugin,
		InProcessDecoder: func(input, output *bytes.Buffer) int {
			return RunDecodeMode(input, output)
		},
		ConfigureEngineLogger: func(loggerName string) {
			ConfigureLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = GetYANG
		cfg.ConfigLogger = func(level string) {
			ConfigureLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.RunCLIDecode = RunCLIDecode
		cfg.RunDecode = RunDecodeMode
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: softver: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{softverPluginName},
	}); err != nil {
		panic("BUG: softver: config need of the network instances: " + err.Error())
	}
}
