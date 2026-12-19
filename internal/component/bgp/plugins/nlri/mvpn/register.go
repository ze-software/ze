// Design: docs/architecture/plugin/plugin-system.md -- MVPN family registration.

package mvpn

import (
	"bytes"
	"flag"
	"io"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlritype"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func init() {
	// RFC 6514: name the PMSI Tunnel attribute (type 22) WITHOUT claiming ze
	// reads it. No parser exists for code 22 — it is absent from
	// knownAttrParsers (internal/core/bgp/attribute/wire.go) and no code reads a
	// PMSI byte — so the name is for rendering only.
	//
	// The distinction is load-bearing rather than cosmetic. PMSI_TUNNEL is
	// optional TRANSITIVE, and RFC 4271 Section 9 says an unrecognized transitive
	// attribute must be passed along with the Partial bit SET. Registering it as
	// recognized suppressed that bit, so ze forwarded a peer's PMSI attribute
	// clean and told the next speaker ze had understood something it never
	// looked at.
	attribute.RegisterNameOnly(22, "PMSI_TUNNEL")

	// RFC 7606 Section 5.4: MCAST-VPN is one of the section's own examples of a typed
	// address family, and RFC 6514 states no deviation, so a route whose type ze does
	// not implement must be discarded. Registered here, beside the families, so
	// removing this plugin removes both the advertisement and the obligation.
	for _, fam := range []Family{IPv4MVPN, IPv6MVPN} {
		if err := nlritype.Register(fam, RecognizeNLRI); err != nil {
			panic("BUG: mvpn: RFC 7606 Section 5.4 recognizer registration failed: " + err.Error())
		}
	}

	reg := registry.Registration{
		Name:         "bgp-nlri-mvpn",
		Description:  "Multicast VPN family plugin (RFC 6514)",
		RFCs:         []string{"6514"},
		SupportsNLRI: true,
		Features:     "nlri",
		Families:     mvpnFamilies(),
		RunEngine:    runMVPNPlugin,
		InProcessDecoder: func(input, output *bytes.Buffer) int {
			return RunDecode(input, output)
		},
		InProcessNLRIDecoder:       DecodeNLRIHex,
		InProcessNLRIEncoder:       EncodeNLRIHex,
		InProcessConfigRouteParser: parseConfigRoute,
		ConfigureEngineLogger: func(loggerName string) {
			SetLogger(slogutil.Logger(loggerName))
		},
	}
	fields := nlriconfig.Fields{Node: nlriconfig.Payload(yang.ZeMvpnConf), Leading: "route-type"}
	parse := func(words []string) (*config.Tree, error) {
		tree, err := fields.Parse(words)
		if err != nil {
			return nil, err
		}
		if err := validateMVPNTree(tree); err != nil {
			return nil, err
		}
		return tree, nil
	}
	format := func(tree *config.Tree) ([]string, error) {
		words, err := fields.Format(tree)
		if err != nil {
			return nil, err
		}
		if err := validateMVPNTree(tree); err != nil {
			return nil, err
		}
		return words, nil
	}
	nlriconfig.Register(reg.Families, fields.Node.Name, parse, format)
	reg.CLIHandler = func(args []string) int {
		var family *string
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			SetLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.ExtraFlags = func(fs *flag.FlagSet) {
			names := mvpnFamilies()
			family = fs.String("family", names[0], "Address family ("+strings.Join(names, " or ")+")")
		}
		cfg.RunCLIWithCtx = func(hex string, text bool, out, errOut io.Writer, _ *flag.FlagSet) int {
			return RunCLIDecode(hex, *family, text, out, errOut)
		}
		cfg.RunDecode = RunDecode
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: mvpn: registration failed: " + err.Error())
	}
}
