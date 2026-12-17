// Design: docs/architecture/api/commands.md — a provider's line renders by its hidden command's declarations
// Related: pipe_partition.go — pipePartition.renderCommand, the one path every reader takes

package command

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// providerRenderAnswer is one route of a provider's answer whose backup, under
// attributes, is an address only the provider's hidden command declares. It
// carries the counters the routes envelope writes beside its list
// (ribrows.Routes), counted over its one row, which is not selected: `| json`
// prints an envelope whose only key holds a list as the bare list
// (unwrapSingleKeyArray), so only the real envelope keeps `routes` a key.
const providerRenderAnswer = `{"routes":[{"prefix":"10.0.0.0/24","protocol":"ospf",` +
	`"next-hop":"192.0.2.1","attributes":{"backup":"192.0.2.3"}}],` +
	`"routes-total":1,"prefixes-total":1,"routes-selected":0}`

// setUpProviderDeclarations opens `show rib` to the test providers
// (setUpMergedProviders) and declares, on an emptied set of declaration
// registries handed back when the test ends, show rib's shape and column order
// with no address field, and the ospf provider's hidden command `show ospf rib`
// with another column order and the address fields next-hop and backup.
func setUpProviderDeclarations(t *testing.T) {
	t.Helper()
	setUpMergedProviders(t)
	for _, empty := range []func() func(){
		shapeRegistry.emptyForTest, columnRegistry.emptyForTest, tableCellRegistry.emptyForTest,
		addressFieldRegistry.emptyForTest, aliasRegistry.emptyForTest,
	} {
		t.Cleanup(empty())
	}
	RegisterShape([]string{testProviderCommand}, ShapeMap)
	RegisterColumns([]string{testProviderCommand}, ColumnOrder{"protocol", "prefix", "backup"})
	RegisterShape([]string{"show ospf rib"}, ShapeMap)
	RegisterColumns([]string{"show ospf rib"}, ColumnOrder{"backup", "prefix", "protocol"})
	RegisterAddressFields([]string{"show ospf rib"}, "next-hop", "backup")
	SetPTRResolver(stubPTRResolver{records: []string{"router1.example.net."}})
	t.Cleanup(func() { SetPTRResolver(nil) })
}

// providerRenderRoute answers the first route of the answer a formatter
// rendered as JSON.
func providerRenderRoute(t *testing.T, rendered string) map[string]any {
	t.Helper()
	var answer struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(rendered), &answer), "rendered: %s", rendered)
	require.Len(t, answer.Routes, 1, "rendered: %s", rendered)
	return answer.Routes[0]
}

// VALIDATES: a line that selects a protocol provider (`show rib ospf`) renders,
// binds and admits by the declarations of the provider's hidden command and
// never by the typed command's: the table style takes the hidden command's
// column order on the one-shot dispatch line, the stream line and the
// formatter alike; `| resolve` is admitted because the hidden command declares
// address fields show rib does not; and it decorates the hidden command's
// fields, `backup` under attributes included.
// PREVENTS: a provider's answer rendered with show rib's column order, its
// address fields dead because the operators were bound to show rib's, and an
// admission that refuses an operator the provider's answer supports.
func TestProviderLineRendersByHiddenCommand(t *testing.T) {
	setUpProviderDeclarations(t)

	hidden := []ColumnOrder{{"backup", "prefix", "protocol"}}
	own := []ColumnOrder{{"protocol", "prefix", "backup"}}
	assert.Equal(t, hidden, readProviderLine(t, "show rib ospf | text").style.orders,
		"the dispatch line renders by the hidden command's order")
	assert.Equal(t, hidden, readProviderLine(t, "show rib | limit protocol ospf | text").style.orders,
		"the pipe form selects the same declarations")
	assert.Equal(t, own, readProviderLine(t, "show rib | text").style.orders,
		"a line that selects no provider renders by the command's own order")
	stream, err := ReadStreamLineWith("show rib ospf | text", StreamRenderingEngine, providerResolver)
	require.NoError(t, err)
	assert.Equal(t, hidden, stream.style.orders, "the stream line renders by the hidden command's order")

	command, format, refusal := processPipesChecked("show rib ospf | resolve | json")
	require.Empty(t, refusal, "| resolve is admitted on the provider's line")
	assert.Equal(t, "show rib ospf", command, "the command dispatched is the line's own")
	route := providerRenderRoute(t, format(providerRenderAnswer))
	assert.Contains(t, route, "next-hop-name", "the hidden command's next-hop is decorated")
	attributes, isObject := route["attributes"].(map[string]any)
	require.True(t, isObject, "attributes: %v", route)
	assert.Contains(t, attributes, "backup-name", "the hidden command's backup is decorated")

	_, _, refusal = processPipesChecked("show rib | resolve | json")
	assert.NotEmpty(t, refusal, "show rib declares no address field, so | resolve is refused there")

	plan, problem := prepareCanonicalDocumentPipes("show rib ospf | resolve | json", "", false, RenderOptions{})
	require.Empty(t, problem, "the counted document admits | resolve on the provider's line")
	assert.Equal(t, hidden, plan.style.orders, "the counted document renders by the hidden command's order")
	assert.Equal(t, "show rib ospf", plan.command, "the counted document dispatches the line's own command")

	line := readProviderLine(t, "show rib ospf | resolve")
	assert.NoError(t, line.ResidualRefusal(), "the dispatcher's admission agrees")
}

// VALIDATES: Tab on a line that selects a protocol provider offers the field
// names of the hidden command's column orders and the generics its
// declarations admit, so Tab, the admission and the renderer read one path.
// PREVENTS: Tab offering show rib's columns, or no `| resolve`, on a line whose
// answer is the provider's.
func TestProviderLineCompletesByHiddenCommand(t *testing.T) {
	setUpProviderDeclarations(t)
	rib := &Node{Name: "rib", WireMethod: "test:show-rib"}
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{"show": {Name: "show", Children: map[string]*Node{"rib": rib}}}})

	assert.Equal(t, []string{"backup", "prefix", "protocol"}, providerTabTexts(t, completer, "show rib ospf | select "),
		"the hidden command's columns, in its order")
	assert.Equal(t, []string{"protocol", "prefix", "backup"}, providerTabTexts(t, completer, "show rib | select "),
		"the command's own columns with no provider selected")
	assert.Contains(t, providerTabTexts(t, completer, "show rib ospf | "), "resolve",
		"the hidden command declares address fields, so | resolve is offered")
	assert.NotContains(t, providerTabTexts(t, completer, "show rib | "), "resolve",
		"show rib declares none, so | resolve is not offered")
}
