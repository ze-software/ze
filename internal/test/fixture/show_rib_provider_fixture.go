// Design: docs/architecture/plugin/plugin-system.md -- One table of Stage 1 checks: the protocol-providers entry
// Related: register_show_rib_provider.go -- the registration of plugin/show-rib-provider
// Related: ../externalyang/fixture_commands.go -- FixtureCommands, the -cmd module that carries the hidden node
// Related: ../../component/plugin/server/provider_forward.go -- forwardToProvider, which reaches this plugin's hidden command

package fixture

import (
	"context"
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// showRIBProviderPlugin is the bus endpoint name the .ci gives this
	// fixture; the daemon's ze.plugin.name wins when it is set.
	showRIBProviderPlugin = "show-rib-provider"
	// showRIBProviderProtocol is fakeredist.ProtocolName
	// (internal/test/plugins/fakeredist), a protocol a ze built with the
	// zetest tag registers and no in-tree plugin provides on show rib. It is
	// copied, not imported: importing that package registers its plugin in le's
	// registry (TestFixtureRegistersNoTestPlugin). A drift between the two is
	// refused at Stage 1 ("names a protocol the engine did not register"), so
	// test/plugin/show-rib-external-provider.ci goes red.
	showRIBProviderProtocol = "fakeredist"
	// showRIBProviderCommand is the command sysrib opens to providers.
	showRIBProviderCommand = "show rib"
	// showRIBProviderHidden is the provider's hidden command: a command of
	// this plugin, hidden in the module it brings, that the dispatcher reaches
	// when a line selects the protocol and refuses when an operator types it.
	showRIBProviderHidden = "show provider-fixture rib"
	// showRIBProviderFamily is the one family the provider answers.
	showRIBProviderFamily = "ipv4/unicast"
	// showRIBProviderNoPipe is the provider-pipe value of a call that received
	// no declared operation.
	showRIBProviderNoPipe = "none"
)

// showRIBProviderRow is the one route the provider answers. Its next hop is
// the fixture's mark, which sysrib's own answer never holds, and ProviderPipe
// echoes the declared operations the forwarded call carried, so a .ci sees
// that the stage selecting the provider was consumed and the others kept in
// their typed order.
type showRIBProviderRow struct {
	Prefix       string `json:"prefix"`
	Family       string `json:"family"`
	Protocol     string `json:"protocol"`
	NextHop      string `json:"next-hop"`
	ProviderPipe string `json:"provider-pipe"`
}

// showRIBProviderAnswerDocument is the provider's answer: the routes
// envelope of show rib, holding one row.
type showRIBProviderAnswerDocument struct {
	Routes []showRIBProviderRow `json:"routes"`
}

// showRIBProviderRegistration is the Stage 1 declaration of the fixture: the
// hidden command, the -cmd module whose node for it carries ze:hidden, and
// one protocol provider on show rib naming that command.
func showRIBProviderRegistration() *sdk.Registration {
	commands := []sdk.CommandDecl{{Name: showRIBProviderHidden}}
	nodes := map[string]externalyang.FixtureNode{
		showRIBProviderHidden: {Summary: "Answer the routes of the show rib provider test fixture.", Hidden: true},
	}
	return &sdk.Registration{
		Commands: commands,
		Schemas:  fixtureCommandSchemasWithNodes(showRIBProviderPlugin, commands, nodes),
		ProtocolProviders: []sdk.ProtocolProviderDecl{{
			Command:       showRIBProviderCommand,
			Protocol:      showRIBProviderProtocol,
			HiddenCommand: showRIBProviderHidden,
			Families:      []string{showRIBProviderFamily},
		}},
	}
}

// showRIBProvider is an external SDK plugin, a process of its own, that
// declares at Stage 1 a protocol provider on show rib and serves its hidden
// command. It shares no state with the daemon: what it answers reaches the
// operator only through the dispatcher's forwarding.
func showRIBProvider(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/show-rib-provider takes no argument")
	}
	registration := showRIBProviderRegistration()
	if declared, err := answerQuery(registration); declared {
		return err
	}
	plugin, err := newObserver(showRIBProviderPlugin)
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // the run result owns transport failures
	plugin.OnExecuteCommand(showRIBProviderAnswer)
	return plugin.Run(ctx, registration)
}

// showRIBProviderAnswer answers the hidden command with the provider's one
// route. It refuses any other command, and any argument, since the
// forwarding hands the hidden command none.
func showRIBProviderAnswer(_, command string, args []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
	if !strings.EqualFold(command, showRIBProviderHidden) {
		return rpc.StatusError, nil, errors.New("plugin/show-rib-provider serves only " + showRIBProviderHidden + ", not " + command)
	}
	if len(args) != 0 {
		return rpc.StatusError, nil, errors.New(showRIBProviderHidden + " takes no argument; the forwarding hands it none")
	}
	return rpc.StatusDone, showRIBProviderAnswerDocument{Routes: []showRIBProviderRow{{
		Prefix:       prefixTestNet1,
		Family:       showRIBProviderFamily,
		Protocol:     showRIBProviderProtocol,
		NextHop:      "198.51.100.77",
		ProviderPipe: showRIBProviderPipe(pipe),
	}}}, nil
}

// showRIBProviderPipe renders the declared operations a call received, in
// their order, each as its name and argument words, joined by " | ", and
// showRIBProviderNoPipe when it received none.
func showRIBProviderPipe(pipe []sdk.PipeOperation) string {
	if len(pipe) == 0 {
		return showRIBProviderNoPipe
	}
	var text textbuf.Buffer
	for i := range pipe {
		if i > 0 {
			text.Str(" | ")
		}
		text.Str(pipe[i].Name)
		for _, arg := range pipe[i].Args {
			text.Byte(' ').Str(arg)
		}
	}
	return text.String()
}
