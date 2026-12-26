// Register the init root command with the command registry.

package init

import (
	"os"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/seedinit"
)

func init() {
	install.RegisterBootstrap(func(dir string) int { return runInstallInit(os.Stdin, os.Stderr, dir) })
	seedinit.Register(runSeedChild)
	registry.MustRegisterRootHandler("init", func(_ *registry.RuntimeContext, args []string) int {
		return Run(args)
	}, registry.Meta{
		ShortHelp: "Initialize a live store or appliance seed with SSH credentials",
		Mode:      "setup",
		Section:   registry.SectionSystem,
		Subs:      "--automatic --managed --hub-ca <file> --hub-trust-first-use --system-name-server <servers> --force --yes --web-cert <address> --web-cert-name <name> --seed --confirm --from <source> --sha256 <hex>",
	})

	// Flag inventory for shell completion (registration over hardcoding).
	// Mirrors the flag.FlagSet declarations in main.go's Run.
	registry.RegisterCommandFlags("init", []registry.FlagSpec{
		{Name: flagAutomatic, Description: "bootstrap noninteractively with a random local credential and loopback SSH listener", ValueHint: registry.FlagValueNone},
		{Name: flagManaged, Description: "enable managed (fleet) mode", ValueHint: registry.FlagValueNone},
		{Name: flagHubCA, Description: "with --managed: file holding the hub's certificate authority root (PEM)", ValueHint: registry.FlagValueFile},
		{Name: flagHubTrustFirstUse, Description: "with --managed: keep the certificate authority the hub presents on the first connection", ValueHint: registry.FlagValueNone},
		{Name: flagSystemNameServer, Description: "with --managed: DNS server(s) for the first start when the hub is written as a name", ValueHint: registry.FlagValueText},
		{Name: "--force", Description: "replace an existing store (moves the old one to .replaced-<date>)", ValueHint: registry.FlagValueNone},
		{Name: "--yes", Description: "skip the confirmation prompt (use with --force)", ValueHint: registry.FlagValueNone},
		{Name: "--web-cert", Description: "generate a TLS certificate for the web server listen address", ValueHint: registry.FlagValueText},
		{Name: "--web-cert-name", Description: "extra DNS name for the TLS certificate SAN", ValueHint: registry.FlagValueText},
		{Name: "--seed", Description: "create an appliance seed artifact without interface discovery", ValueHint: registry.FlagValueNone},
		{Name: flagConfirm, Description: "ask about each discovered interface and write only the ones answered yes", ValueHint: registry.FlagValueNone},
		{Name: "--from", Description: "import a blob artifact from a local path or a URL into the live store", ValueHint: registry.FlagValueFile},
		{Name: "--sha256", Description: "refuse the --from source unless its bytes have this SHA-256 (64 hex digits)", ValueHint: registry.FlagValueText},
	})
}
