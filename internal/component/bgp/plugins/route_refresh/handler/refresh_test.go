package handler

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

// familyArgs answers tokens judged against the family leaf ze-refresh-cmd.yang
// declares on refresh, borr and eorr, as the dispatcher judges them before a
// handler runs.
func familyArgs(t *testing.T, tokens ...string) command.ValidatedArgs {
	t.Helper()
	def := commandtest.Must(command.NewStringArg(leafFamily, nil, nil, command.ArgOptions{Mandatory: true}))
	validated, err := command.ValidateArgs(tokens, []command.ArgDef{def}, nil)
	require.NoError(t, err)
	return validated
}

// TestHandlerRefresh verifies handleRefresh sends ROUTE-REFRESH.
//
// VALIDATES: Refresh handler parses family and calls reactor.SendRefresh.
// PREVENTS: Route refresh requests not reaching reactor (RFC 2918).
func TestHandlerRefresh(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)

	resp, err := handleRefresh(ctx, familyArgs(t, "ipv4/unicast"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, reactor.sendRefreshCalled)
}

// TestHandlerBoRR verifies handleBoRR sends BoRR marker.
//
// VALIDATES: BoRR handler parses family and calls reactor.SendBoRR.
// PREVENTS: Route refresh markers not reaching reactor.
func TestHandlerBoRR(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)

	resp, err := handleBoRR(ctx, familyArgs(t, "ipv4/unicast"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, reactor.sendBoRRCalled)
}

// TestHandlerEoRR verifies handleEoRR sends EoRR marker.
//
// VALIDATES: EoRR handler parses family and calls reactor.SendEoRR.
// PREVENTS: Route refresh markers not reaching reactor.
func TestHandlerEoRR(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)

	resp, err := handleEoRR(ctx, familyArgs(t, "ipv4/unicast"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, reactor.sendEoRRCalled)
}

// TestHandlerRefreshFamilyByKeyword verifies the handlers read the family
// typed after its keyword as well as typed bare.
//
// VALIDATES: `borr family ipv4/unicast` reaches SendBoRR, the family bound by
// its keyword rather than read as the first word.
// PREVENTS: the keyword itself taken as the family (`"family" is not an
// address family this router knows`).
func TestHandlerRefreshFamilyByKeyword(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)

	resp, err := handleBoRR(ctx, familyArgs(t, "family", "ipv4/unicast"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, reactor.sendBoRRCalled)
}

// TestHandlerRefreshUnknownFamilyIsAnOperatorError verifies that refresh,
// borr and eorr refuse a family the registry does not hold with an operator
// error whose fix is the command typed again with a known family.
//
// VALIDATES: for each verb, the answer and the returned error are the same
// operator error: the problem names the family typed, the why says the
// message carries one AFI/SAFI and lists the known families, and the fix is
// `request peer <selector> <verb> family ipv4/unicast` with the selector
// typed, ipv4/unicast offered though bgp-ls/bgp-ls sorts first; nothing
// reaches the reactor.
// PREVENTS: the bare `invalid family: <word>` refusal, which named neither
// why nor the command that works, and a fix offering bgp-ls/bgp-ls for a
// ROUTE-REFRESH because it is the first registered family in name order.
func TestHandlerRefreshUnknownFamilyIsAnOperatorError(t *testing.T) {
	family.RegisterTestFamilies()
	families := family.RegisteredFamilyNames()
	require.NotEmpty(t, families)
	slices.Sort(families)
	require.Less(t, families[0], "ipv4/unicast", "a family sorts before the one the fix offers")
	_, known := family.LookupFamily("ipv4/unicast")
	require.True(t, known, "the fix names a family the handler accepts")

	verbs := []struct {
		verb    string
		handler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)
	}{
		{verb: "refresh", handler: handleRefresh},
		{verb: "borr", handler: handleBoRR},
		{verb: "eorr", handler: handleEoRR},
	}
	for _, v := range verbs {
		t.Run(v.verb, func(t *testing.T) {
			reactor := &mockReactor{}
			ctx := newTestContext(reactor)
			ctx.Peer = "edge1"

			resp, err := v.handler(ctx, familyArgs(t, "ipv9/bogus"))
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, err.Error(), resp.Error, "the answer is the operator error the handler returned")

			assert.Equal(t, `"ipv9/bogus" is not an address family this router knows`, refusal.Problem())
			assert.Contains(t, refusal.Why(), "one AFI/SAFI")
			assert.Contains(t, refusal.Why(), "ipv4/unicast", "the why lists the registered families")
			assert.Equal(t, "request peer edge1 "+v.verb+" family ipv4/unicast", refusal.Fix())

			assert.False(t, reactor.sendRefreshCalled)
			assert.False(t, reactor.sendBoRRCalled)
			assert.False(t, reactor.sendEoRRCalled)
		})
	}
}

// refusingReactor refuses every refresh, BoRR and EoRR with refusal.
type refusingReactor struct {
	*mockReactor
	refusal error
}

func (r *refusingReactor) SendRefresh(*selector.Selector, uint16, uint8, plugin.Sender) error {
	return r.refusal
}

func (r *refusingReactor) SendBoRR(*selector.Selector, uint16, uint8, plugin.Sender) error {
	return r.refusal
}

func (r *refusingReactor) SendEoRR(*selector.Selector, uint16, uint8, plugin.Sender) error {
	return r.refusal
}

// TestHandlerRefreshAnswersTheReactorsRefusal verifies a refusal the reactor
// wrote for the operator is the command's answer.
//
// VALIDATES: refresh, borr and eorr answer an error whose text is the operator
// error the reactor returned, with its fix.
// PREVENTS: a refresh that sent nothing reading as a success, and a prefix in
// front of the problem line.
func TestHandlerRefreshAnswersTheReactorsRefusal(t *testing.T) {
	family.RegisterTestFamilies()
	refusal := opererr.New("no route refresh was sent", "the session does not carry the family", "ze show bgp peer")
	for name, handler := range map[string]func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error){
		"refresh": handleRefresh,
		"borr":    handleBoRR,
		"eorr":    handleEoRR,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := newTestContext(&refusingReactor{mockReactor: &mockReactor{}, refusal: refusal})

			resp, err := handler(ctx, familyArgs(t, "ipv6/unicast"))

			require.ErrorIs(t, err, refusal)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, refusal.Error(), resp.Error)
		})
	}
}

// TestHandlerRefreshMissingFamily verifies refresh commands reject missing family.
//
// VALIDATES: BoRR/EoRR require family argument, and the refusal is an
// operator error whose fix is the command with a family, for the selector
// typed (none, so every peer: `*`).
// PREVENTS: Panic on missing args, and a bare usage line with no why.
func TestHandlerRefreshMissingFamily(t *testing.T) {
	family.RegisterTestFamilies()
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)

	resp, err := handleBoRR(ctx, commandtest.Args())
	require.Error(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, err.Error(), resp.Error)
	assert.Equal(t, "the borr command names no address family", refusal.Problem())
	assert.Contains(t, refusal.Why(), "one AFI/SAFI")
	assert.Equal(t, "request peer * borr family ipv4/unicast", refusal.Fix())
	assert.False(t, reactor.sendBoRRCalled)
}
