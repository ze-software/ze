// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- OSPF answers show rib ospf as a protocol provider
// Related: show_rib_provider.go -- the provider whose fast-reroute rows carry backup
// Related: register.go -- commandDecls declares backup as an address field of the hidden command

package ospf

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// ospfStubResolver answers one name for every address, so `| resolve`
// decorates a field the instant it is selected.
type ospfStubResolver struct{}

func (ospfStubResolver) ResolvePTR(string) ([]string, error) {
	return []string{"router1.example.net."}, nil
}

// ospfShowRIBResolver resolves `show rib` as the dispatcher would, with no leaf.
func ospfShowRIBResolver(words []string) (command.CommandResolution, error) {
	if len(words) >= 2 && words[0] == "show" && words[1] == "rib" {
		return command.CommandResolution{Path: ribProviderCommand, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
	}
	return command.CommandResolution{}, nil
}

// VALIDATES: `show rib ospf | fast-reroute | resolve` (written in its canonical
// pipe form, `show rib | limit protocol ospf`, which this package can read
// with no system RIB linked) adds backup-name beside the backup under
// attributes: the residual `| resolve` is bound to the address fields the
// hidden command show ospf rib declares, backup among them, and admitted by
// them.
// PREVENTS: the backup address field declared on the hidden command and read
// by nothing, so `| resolve` names the primary next hop and never its backup.
func TestOSPFRibFastRerouteResolveNamesBackup(t *testing.T) {
	t.Cleanup(command.EmptyProtocolProvidersForTest())
	t.Cleanup(command.EmptyPipeFiltersForTest())
	command.RegisterPipeFilters([]string{ribProviderCommand}, command.PipeFilter{
		Name: "limit", Argument: command.ArgText, Keys: []string{ribrows.KeyProtocol, ribrows.KeyFamily},
	})
	command.RegisterProviderCommand(ribProviderCommand)
	command.RegisterProtocolProvider(ribProvider())
	registerOSPFPipesForStage4Test(t)
	command.SetPTRResolver(ospfStubResolver{})
	t.Cleanup(func() { command.SetPTRResolver(nil) })

	line, err := command.ReadDispatchLineWith("show rib | limit protocol ospf | fast-reroute | resolve | json", ospfShowRIBResolver)
	require.NoError(t, err)
	_, hidden, selected := line.Provider()
	require.True(t, selected, "the line selects the ospf provider")
	assert.Equal(t, cmdShowRIBProvider, hidden)
	require.NoError(t, line.ResidualRefusal(), "| resolve is admitted by the hidden command's address fields")

	raw, err := json.Marshal(ribProviderAnswer(ospfRibTestSources(), &ribProviderQuery{fastReroute: true}))
	require.NoError(t, err)
	rendered, _, failure := line.ApplyAnswerStep(string(raw))
	require.Empty(t, failure)
	var answer struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(rendered), &answer), "rendered: %s", rendered)
	require.NotEmpty(t, answer.Routes)
	protected := answer.Routes[0]
	attributes, isObject := protected["attributes"].(map[string]any)
	require.True(t, isObject, "a row's attributes are an object: %v", protected)
	assert.Equal(t, "192.0.2.3", attributes["backup"], "the first row is the LFA-protected one")
	assert.Contains(t, attributes, "backup-name", "the backup under attributes is resolved")
	assert.Contains(t, protected, "next-hop-name", "the primary next hop is resolved too")
}
