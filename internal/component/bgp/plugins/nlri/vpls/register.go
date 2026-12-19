// Design: docs/architecture/plugin/plugin-system.md -- VPLS family registration.

package vpls

import (
	"bytes"
	"flag"
	"io"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/internal/row"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func init() {
	reg := registry.Registration{
		Name:         "bgp-nlri-vpls",
		Description:  "VPLS family plugin (RFC 4761)",
		RFCs:         []string{"4761", "4762"},
		SupportsNLRI: true,
		Features:     "nlri",
		Families:     []string{familyVPLS},
		RunEngine:    runVPLSPlugin,
		InProcessDecoder: func(input, output *bytes.Buffer) int {
			return RunDecode(input, output)
		},
		InProcessNLRIDecoder:       DecodeNLRIHex,
		InProcessNLRIEncoder:       EncodeNLRIHex,
		InProcessRouteEncoder:      EncodeRoute,
		InProcessConfigRouteParser: parseConfigRoute,
		ConfigureEngineLogger: func(loggerName string) {
			SetLogger(slogutil.Logger(loggerName))
		},
	}
	fields := row.Fields{Node: row.Payload(yang.ZeVplsConf)}
	nlriconfig.Register(reg.Families, fields.Node.Name, fields.Parse, fields.Format)
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			SetLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.RunCLIWithCtx = func(hex string, text bool, out, errOut io.Writer, _ *flag.FlagSet) int {
			return RunCLIDecode(hex, familyVPLS, text, out, errOut)
		}
		cfg.RunDecode = RunDecode
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: vpls: registration failed: " + err.Error())
	}
}
