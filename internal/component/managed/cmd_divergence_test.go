package managed

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/storage/daemonroute"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/fleet"
)

// The client of the divergence tests, the secret the hub serves it and the
// secret its local edit rotated to.
const (
	divergenceClient       = "edge-01"
	divergenceServedSecret = "edge-01-served-secret-of-32-characters"
	divergenceHeldSecret   = "edge-01-rotated-secret-of-32-characters"
)

// divergenceClientConfig is a managed client's configuration with its hub at
// host, authenticated with secret.
func divergenceClientConfig(host, secret string) string {
	return "bus {\n    hub {\n        client " + divergenceClient + " {\n            address " + host +
		";\n            port 1791;\n            secret \"" + secret + "\";\n        }\n    }\n}\n"
}

// divergenceHubConfig is the hub's own configuration: one serving block that
// declares the divergence client.
const divergenceHubConfig = `bus {
    hub {
        server central {
            ip 127.0.0.1;
            port 1790;
            secret "central-plugin-secret-of-32-characters";
            client edge-01 {
                secret "edge-01-served-secret-of-32-characters";
            }
        }
    }
}
`

// divergenceEdited and divergenceReceived are the two times of every held
// copy the tests store.
var (
	divergenceEdited   = time.Date(2026, 11, 19, 9, 30, 0, 0, time.UTC)
	divergenceReceived = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
)

// divergenceHeldKey is the store key of the held copy of client name.
func divergenceHeldKey(name string) string {
	return managedhub.HeldRecordKey(name)
}

// divergenceHeldRecord is the stored form of a held copy of content, as the
// managed server writes it (managedhub.ReadHeldRecord decodes it).
func divergenceHeldRecord(t *testing.T, content string) string {
	t.Helper()
	encoded, err := json.Marshal(struct {
		Version    string    `json:"version"`
		Config     []byte    `json:"config"`
		EditedAt   time.Time `json:"edited-at"`
		ReceivedAt time.Time `json:"received-at"`
	}{fleet.VersionHash([]byte(content)), []byte(content), divergenceEdited, divergenceReceived})
	require.NoError(t, err)
	return string(encoded)
}

// divergenceArgs answers the validated arguments of a show that narrows to
// divergenceClient via | limit name <client>.
func divergenceArgs(t *testing.T) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	return validated.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafDivergenceName, divergenceClient}}})
}

// showDivergenceToEveryone answers the show of divergenceClient on the daemon
// route, for a caller no authorization limits.
func showDivergenceToEveryone(t *testing.T) command.LocalAnswer {
	t.Helper()
	scope := managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{})
	return command.AnswerRemote(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceShowWith(args, noDivergenceDaemon, scope)
	}, divergenceArgs(t))
}

// installServing installs a divergence target whose server serves the named
// clients, and withdraws it when the test ends.
func installServing(t *testing.T, clients ...string) {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	InstallDivergenceTarget(&DivergenceTarget{
		Store:               store,
		ServesClient:        func(name string) bool { return slices.Contains(clients, name) },
		NotifyConfigChanged: func(string) {},
	})
	t.Cleanup(func() {
		InstallDivergenceTarget(nil)
		assert.NoError(t, store.Close())
	})
}

// noDivergenceDaemon is the ask of a host where no daemon answers.
func noDivergenceDaemon(string) (string, error) { return "", errNoDaemon }

// TestShowDivergenceMasksSecrets proves that the show of one client answers
// the diff of the hub's configuration to the client's with every secret masked
// and no configuration text, and that its count is its number of changes.
//
// Method: the daemon route over a store holding the configuration the hub
// serves the client and a held copy whose edit rotated the client's secret and
// moved its hub host; the answer is encoded as a surface would encode it.
// VALIDATES: spec-fleet-7 AC-10 (diff entries, every secret masked, count, D,
// V, edited-at, received-at) and the Security Review (no configuration text).
// PREVENTS: a show that prints either secret, answers the texts, or counts
// something other than its entries.
// MUTATION: drop the infra.DiffConfigs masking, or answer record.Config():
// the secret assertions go red.
func TestShowDivergenceMasksSecrets(t *testing.T) {
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	held := divergenceClientConfig("10.0.0.2", divergenceHeldSecret)
	fleetStatusStore(t,
		map[string]string{divergenceHeldKey(divergenceClient): divergenceHeldRecord(t, held)},
		map[string]string{managedhub.ClientConfigKey(divergenceClient): served})
	installServing(t, divergenceClient)

	got := showDivergenceToEveryone(t)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	detail, isDetail := got.Payload.(divergenceDetail)
	require.True(t, isDetail, "payload is %T, want a divergence detail", got.Payload)

	assert.Equal(t, divergenceClient, detail.Client)
	assert.True(t, detail.Declared)
	assert.Equal(t, fleet.VersionHash([]byte(held)), detail.DeviceVersion)
	assert.Equal(t, fleet.VersionHash([]byte(served)), detail.HubVersion)
	assert.Equal(t, "2026-11-19T09:30:00Z", detail.EditedAt)
	assert.Equal(t, "2026-11-19T10:00:00Z", detail.ReceivedAt)
	assert.Equal(t, divergenceRevertNone, detail.Revert)
	require.True(t, detail.DiffAvailable, "diff unavailable: %s", detail.DiffUnavailable)
	require.NotNil(t, detail.ChangeCount)
	assert.Equal(t, len(detail.Changes), *detail.ChangeCount)
	assert.Equal(t, []divergenceChange{
		{Path: "bus/hub/client/edge-01/address", Change: changeChanged, Old: "10.0.0.1", New: "10.0.0.2"},
		{Path: "bus/hub/client/edge-01/secret", Change: changeChanged, Old: config.SecretDataPlaceholder, New: config.SecretDataPlaceholder},
	}, detail.Changes)

	encoded, err := json.Marshal(got.Payload)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), divergenceServedSecret)
	assert.NotContains(t, string(encoded), divergenceHeldSecret)
	assert.NotContains(t, string(encoded), "address 10.0.0.2", "the answer carries configuration text")
}

// TestShowDivergenceMarksTemplateSecret proves that the show of one client
// says that only a secret of a template changed, and prints neither secret.
//
// Method: the daemon route over two configurations whose template differs in
// one $9$ text, then the local route over the JSON of that answer.
// VALIDATES: spec-fleet-2 AC-23 on the divergence view.
// PREVENTS: a change with two equal texts and no reason, and the $9$ text of a
// template, which anybody can decode.
// MUTATION: drop SecretChanged from the entry divergenceChanges builds for a
// changed path, or the JSON name of the field.
func TestShowDivergenceMarksTemplateSecret(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	t.Cleanup(yangtest.UseTemplateModule(t))
	servedToken, err := secret.Encode("first-value")
	require.NoError(t, err)
	heldToken, err := secret.Encode("other-value")
	require.NoError(t, err)
	source := func(token string) string {
		return "template-probe { target { host edge-01; token " + token + "; } }"
	}
	configured := func(token string) string {
		return "template-probe {\n\ttemplate edge {\n\t\tsource " + config.QuoteIfNeeded(source(token)) + "\n\t}\n}\n"
	}
	fleetStatusStore(t,
		map[string]string{divergenceHeldKey(divergenceClient): divergenceHeldRecord(t, configured(heldToken))},
		map[string]string{managedhub.ClientConfigKey(divergenceClient): configured(servedToken)})
	installServing(t, divergenceClient)

	got := showDivergenceToEveryone(t)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	detail, isDetail := got.Payload.(divergenceDetail)
	require.True(t, isDetail, "payload is %T, want a divergence detail", got.Payload)
	require.True(t, detail.DiffAvailable, "diff unavailable: %s", detail.DiffUnavailable)
	masked := source(`"` + config.SecretDataPlaceholder + `"`)
	want := []divergenceChange{{
		Path: "template-probe/template/edge/source", Change: changeChanged, Old: masked, New: masked, SecretChanged: true,
	}}
	assert.Equal(t, want, detail.Changes)

	encoded, err := json.Marshal(got.Payload)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), servedToken)
	assert.NotContains(t, string(encoded), heldToken)
	assert.Contains(t, string(encoded), `"secret-changed":true`)

	drawn, answered := daemonDivergenceDetail(func(string) (string, error) { return string(encoded), nil }, divergenceClient)
	require.True(t, answered)
	assert.Equal(t, want, drawn.Changes)
}

// TestShowDivergenceListMarksOrphan proves that the list, with no daemon,
// answers every held copy with both hashes and the two times, and reads which
// clients are declared from the server blocks of the hub's stored
// configuration: a copy of a client no block declares is listed as such.
//
// VALIDATES: spec-fleet-7 AC-1 (the list names D and V), E-11 (an orphaned
// copy is reported), the local route of a stopped hub.
// PREVENTS: an orphaned copy hidden from the operator, or listed as served.
func TestShowDivergenceListMarksOrphan(t *testing.T) {
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	held := divergenceClientConfig("10.0.0.2", divergenceHeldSecret)
	fleetStatusStore(t,
		map[string]string{
			divergenceHeldKey(divergenceClient): divergenceHeldRecord(t, held),
			divergenceHeldKey("gone-01"):        divergenceHeldRecord(t, held),
		},
		map[string]string{
			fleetStatusConfigName:                        divergenceHubConfig,
			managedhub.ClientConfigKey(divergenceClient): served,
		})

	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	got := command.AnswerLocal(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceListWith(args, noDivergenceDaemon, managedhub.FleetDeviceScope{})
	}, validated)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	list, isList := got.Payload.(divergenceList)
	require.True(t, isList, "payload is %T, want a divergence list", got.Payload)

	assert.Equal(t, []divergenceRow{
		{
			Client: divergenceClient, Declared: true, DeviceVersion: fleet.VersionHash([]byte(held)),
			HubVersion: fleet.VersionHash([]byte(served)), EditedAt: "2026-11-19T09:30:00Z",
			ReceivedAt: "2026-11-19T10:00:00Z", Revert: divergenceRevertNone,
		},
		{
			Client: "gone-01", Declared: false, DeviceVersion: fleet.VersionHash([]byte(held)),
			HubVersion: "", EditedAt: "2026-11-19T09:30:00Z",
			ReceivedAt: "2026-11-19T10:00:00Z", Revert: divergenceRevertNone,
		},
	}, list.Clients)
}

// TestShowDivergenceListAnswersUnreadableRow proves that one held copy the
// store cannot decode is answered as an unreadable row with its reason, and
// that the list still answers every other copy.
//
// Method: a stopped hub's store with one good copy and one undecodable one;
// the list with no daemon.
// VALIDATES: spec-fleet-7 AC-1 (the list names every holding client), E-11.
// PREVENTS: one damaged key hiding every client that holds.
// MUTATION: return the read error from readDivergenceList, and this fails.
func TestShowDivergenceListAnswersUnreadableRow(t *testing.T) {
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	held := divergenceClientConfig("10.0.0.2", divergenceHeldSecret)
	fleetStatusStore(t,
		map[string]string{
			divergenceHeldKey(divergenceClient): divergenceHeldRecord(t, held),
			divergenceHeldKey("broken-01"):      "not a held record",
		},
		map[string]string{
			fleetStatusConfigName:                        divergenceHubConfig,
			managedhub.ClientConfigKey(divergenceClient): served,
		})

	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	got := command.AnswerLocal(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceListWith(args, noDivergenceDaemon, managedhub.FleetDeviceScope{})
	}, validated)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	list, isList := got.Payload.(divergenceList)
	require.True(t, isList, "payload is %T, want a divergence list", got.Payload)

	require.Len(t, list.Clients, 2)
	broken := list.Clients[0]
	assert.Equal(t, "broken-01", broken.Client)
	assert.False(t, broken.Declared)
	assert.Empty(t, broken.DeviceVersion)
	assert.Equal(t, "the held configuration of client broken-01 could not be read from the store", broken.Unreadable,
		"the cell is the problem line alone, so the table renders the row on one line")
	assert.Equal(t, divergenceRow{
		Client: divergenceClient, Declared: true, DeviceVersion: fleet.VersionHash([]byte(held)),
		HubVersion: fleet.VersionHash([]byte(served)), EditedAt: "2026-11-19T09:30:00Z",
		ReceivedAt: "2026-11-19T10:00:00Z", Revert: divergenceRevertNone,
	}, list.Clients[1])
}

// TestShowDivergenceListKeepsCopyOfUnservedRow proves that a row whose
// served configuration cannot be read keeps every field the held copy gives,
// and carries one line saying why.
//
// Method: a held copy read from a store, and the refusal readServedConfig
// answers; the row unservedDivergenceRow builds from them.
// VALIDATES: review round 2 finding 4 (spec-fleet-7 AC-1, the list names the
// held version of every holding client).
// PREVENTS: an unreadable row that drops the device version the hub read, and
// a multi-line cell that breaks the table row.
// MUTATION: answer unreadableDivergenceRow for an unreadable served
// configuration in readDivergenceList, and the device version is empty.
func TestShowDivergenceListKeepsCopyOfUnservedRow(t *testing.T) {
	held := divergenceClientConfig("10.0.0.2", divergenceHeldSecret)
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup
	require.NoError(t, store.WriteKey(divergenceHeldKey(divergenceClient), []byte(divergenceHeldRecord(t, held))))
	record, stored, err := readHeld(store, divergenceClient)
	require.NoError(t, err)
	require.True(t, stored)
	const problem = "the configuration this hub serves client " + divergenceClient + " could not be read from the store"
	refusal := opererr.Wrap(errors.New("the key is damaged"), problem,
		"its hash and its diff with the client's configuration are what the divergence views compare", fixCheckStore)

	row := unservedDivergenceRow(divergenceClient, record, func(string) bool { return true }, refusal)

	assert.Equal(t, divergenceRow{
		Client: divergenceClient, Declared: true, DeviceVersion: fleet.VersionHash([]byte(held)),
		EditedAt: "2026-11-19T09:30:00Z", ReceivedAt: "2026-11-19T10:00:00Z", Unreadable: problem,
	}, row)
}

// TestShowDivergenceUncheckedPluginDegrades proves that a held copy holding a
// section of an external plugin the hub holds no schema of still answers its
// hashes and times, with the diff unavailable and the reason naming the
// plugin, rather than failing the command.
//
// VALIDATES: spec-fleet-7 AC-10 (unchecked plugin) and R-5.
// PREVENTS: a show that refuses the whole command, or answers a change count
// of zero, for a client whose diff the hub cannot compute.
func TestShowDivergenceUncheckedPluginDegrades(t *testing.T) {
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	held := served + "bus {\n    endpoint acme {\n        external {\n            run \"acme-monitor\";\n        }\n    }\n}\nacme {\n    interval 7;\n}\n"
	fleetStatusStore(t,
		map[string]string{divergenceHeldKey(divergenceClient): divergenceHeldRecord(t, held)},
		map[string]string{managedhub.ClientConfigKey(divergenceClient): served})
	installServing(t, divergenceClient)

	got := showDivergenceToEveryone(t)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	detail, isDetail := got.Payload.(divergenceDetail)
	require.True(t, isDetail, "payload is %T, want a divergence detail", got.Payload)

	assert.Equal(t, fleet.VersionHash([]byte(held)), detail.DeviceVersion)
	assert.Equal(t, fleet.VersionHash([]byte(served)), detail.HubVersion)
	assert.False(t, detail.DiffAvailable)
	assert.Nil(t, detail.ChangeCount, "an unavailable diff answers no count")
	assert.Empty(t, detail.Changes)
	assert.Contains(t, detail.DiffUnavailable, "acme")
	assert.True(t, strings.HasSuffix(detail.DiffUnavailable, "fix: restart ze"), "the fix is not last: %s", detail.DiffUnavailable)
	assert.NotContains(t, detail.DiffUnavailable, "interval 7", "the reason quotes configuration text")
}

// TestShowDivergenceRefusesWithoutRecord proves the show of a client the hub
// keeps no copy for is refused with the list as its fix.
//
// VALIDATES: an operator error with the fix last (ai/rules/user-facing-errors.md).
// PREVENTS: an empty document read as a client that agrees with its hub.
func TestShowDivergenceRefusesWithoutRecord(t *testing.T) {
	fleetStatusStore(t, nil, nil)
	installServing(t, divergenceClient)

	got := showDivergenceToEveryone(t)
	assert.Equal(t, 1, got.Code)
	assert.Contains(t, got.Diagnostic, "keeps no held configuration for client "+divergenceClient)
	assert.True(t, strings.HasSuffix(strings.TrimSpace(got.Diagnostic), pathDivergenceList), "diagnostic: %s", got.Diagnostic)
}

// TestDivergenceLocalRouteDrawsDaemonAnswer proves that the local route
// answers what a running daemon answered, sending it the command line, and
// that an answer of another shape is not drawn.
//
// VALIDATES: the local route reports the running server's declared clients.
// PREVENTS: a stopped-hub answer shown while a daemon runs, or another
// document read as a divergence answer.
func TestDivergenceLocalRouteDrawsDaemonAnswer(t *testing.T) {
	fleetStatusStore(t, nil, nil)
	daemonList := `{"clients":[{"client":"edge-01","declared":true,"device-version":"0123456789abcdef",` +
		`"hub-version":"fedcba9876543210","edited-at":"","received-at":"2026-11-19T10:00:00Z","revert":"none"}]}`
	var asked []string
	ask := func(line string) (string, error) { //nolint:unparam // it MUST have the daemon ask's shape, and this daemon always answers
		asked = append(asked, line)
		return daemonList, nil
	}
	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	got := command.AnswerLocal(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceListWith(args, ask, managedhub.FleetDeviceScope{})
	}, validated)
	require.Equal(t, 0, got.Code, "diagnostic: %s", got.Diagnostic)
	list, isList := got.Payload.(divergenceList)
	require.True(t, isList)
	require.Len(t, list.Clients, 1)
	assert.True(t, list.Clients[0].Declared)
	assert.Equal(t, []string{pathDivergenceList}, asked)

	_, answered := daemonDivergenceList(func(string) (string, error) { return `{"managed":true}`, nil })
	assert.False(t, answered, "another document was read as the list")
	_, answered = daemonDivergenceDetail(func(line string) (string, error) {
		assert.Equal(t, "show fleet divergence | limit name other-01", line)
		return `{"client":"edge-01"}`, nil
	}, "other-01")
	assert.False(t, answered, "the show of another client was drawn")
}

// TestCompleteDivergenceClients proves `show fleet divergence` advertises
// `| limit name` through pipe filter registration and Tab completion without
// leaking `limit` onto sibling `show fleet divergence list`.
//
// VALIDATES: the Integration Checklist completion row of spec-fleet-7 and
// pipe-filter child boundary isolation.
// PREVENTS: missing | limit name completion or filter leakage onto the list.
func TestCompleteDivergenceClients(t *testing.T) {
	filters := command.PipeFiltersForCommand(pathDivergenceShow)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, command.ArgText, filters[0].Argument)
	assert.Equal(t, []string{leafDivergenceName}, filters[0].Keys)
	assert.Empty(t, command.PipeFiltersForCommand(pathDivergenceList))

	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	completer := command.NewTreeCompleter(configyang.BuildCommandTree(schema))

	completeTexts := func(line string) []string {
		var values []string
		for _, suggestion := range completer.Complete(line) {
			values = append(values, suggestion.Text)
		}
		return values
	}
	assert.Equal(t, []string{pipeOpLimit}, completeTexts(pathDivergenceShow+" | lim"))
	assert.Equal(t, []string{leafDivergenceName}, completeTexts(pathDivergenceShow+" | limit "))
	assert.Empty(t, completeTexts(pathDivergenceList+" | lim"))
}

// TestDivergenceRefusalNamesTypedCommand proves every problem line of the
// show, the adopt and the revert names the command as an operator types it,
// and the placeholder when the line named no client.
//
// VALIDATES: review round 2 finding 2 (ai/rules/user-facing-errors.md: the
// message names what the operator typed).
// PREVENTS: a refusal that names `request fleet divergence name revert`.
func TestDivergenceRefusalNamesTypedCommand(t *testing.T) {
	assert.Equal(t, "show fleet divergence | limit name edge-01", divergenceShowCommand(divergenceClient))
	assert.Equal(t, "show fleet divergence | limit name <client>", divergenceShowCommand(""))
	assert.Equal(t, "request fleet divergence name edge-01 revert: the held configuration of edge-01 was not reverted",
		revertProblem(divergenceClient))
	assert.Equal(t, "update fleet divergence name edge-01 adopt: the held configuration of edge-01 was not adopted",
		adoptProblem(divergenceClient))

	unnamed, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	_, showRefusal := divergenceShowLimitName(unnamed)
	require.NotNil(t, showRefusal)
	assert.Equal(t, "show fleet divergence | limit name <client>: no client was named", showRefusal.Problem())
	assert.Equal(t, pathDivergenceList, showRefusal.Fix())
	_, _, _, revertRefusal := revertArgs(unnamed)
	require.NotNil(t, revertRefusal)
	assert.Equal(t, "request fleet divergence name <client> revert: no client was named", revertRefusal.Problem())
	_, _, adoptRefusal := adoptArgs(unnamed)
	require.NotNil(t, adoptRefusal)
	assert.Equal(t, "update fleet divergence name <client> adopt: no client was named", adoptRefusal.Problem())
}

// TestDivergenceExtraWordRefusedOnBothRoutes proves a divergence command typed
// with a word it does not declare is refused the same way on both routes,
// naming the client and the word.
//
// VALIDATES: TestLocalCommandDaemonMatchesLocal/show_fleet_divergence
// (cmd/ze/hub), and extra-word refusal on adopt/revert.
// PREVENTS: an extra positional word being ignored on either route.
func TestDivergenceExtraWordRefusedOnBothRoutes(t *testing.T) {
	const extra = "ze-match-no-such-word"

	// The show of one client: the words after the command are judged once, by
	// the line reader every route uses (command.CanonicalLine, read by the
	// daemon dispatcher and the local-data route alike), so both routes refuse
	// an extra word in the same words before the handler runs. One word is the
	// client (the default selector); two words are refused with the pipe fix.
	line, err := command.CanonicalLine(pathDivergenceShow + " " + divergenceClient)
	require.NoError(t, err)
	assert.Equal(t, pathDivergenceShow+" | limit name "+divergenceClient, line)
	for _, typed := range []string{
		pathDivergenceShow + " " + divergenceClient + " " + extra,
		pathDivergenceShow + " " + leafDivergenceName + " " + divergenceClient,
	} {
		_, err := command.CanonicalLine(typed)
		refusal, operator := errors.AsType[*opererr.Error](err)
		require.True(t, operator, "%s must be refused: %v", typed, err)
		assert.Contains(t, refusal.Problem(), "does not take", typed)
		assert.Equal(t, pathDivergenceShow+" | limit name name1", refusal.Fix(), typed)
	}

	// Conflicting | limit name values and unknown pipe ops are refused cleanly.
	conflict := mustValidate(t, nil, nil).WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafDivergenceName, divergenceClient}},
		{Name: pipeOpLimit, Args: []string{leafDivergenceName, "edge-02"}},
	})
	_, conflictRefusal := divergenceShowLimitName(conflict)
	require.NotNil(t, conflictRefusal)
	assert.Contains(t, conflictRefusal.Problem(), "conflicting client names")
	assert.Equal(t, "show fleet divergence | limit name edge-02", conflictRefusal.Fix())

	unknownOp := mustValidate(t, nil, nil).WithPipeOperations([]command.PipeOperation{
		{Name: "other", Args: []string{"x"}},
	})
	_, unknownOpRefusal := divergenceShowLimitName(unknownOp)
	require.NotNil(t, unknownOpRefusal)
	assert.Contains(t, unknownOpRefusal.Problem(), "unknown pipe operation other")
	assert.Equal(t, "show fleet divergence | limit name <client>", unknownOpRefusal.Fix())

	// A valid | limit name selector is read cleanly.
	client, validRefusal := divergenceShowLimitName(divergenceArgs(t))
	assert.Nil(t, validRefusal)
	assert.Equal(t, divergenceClient, client)

	name, err := command.NewStringArg(leafDivergenceName, nil, nil, command.ArgOptions{})
	require.NoError(t, err)
	hash, err := command.NewStringArg(leafDivergenceVersion, nil, nil, command.ArgOptions{})
	require.NoError(t, err)
	hub, err := command.NewStringArg(leafDivergenceHubVersion, nil, nil, command.ArgOptions{})
	require.NoError(t, err)
	adopt := mustValidate(t, []string{divergenceClient, extra, leafDivergenceVersion, "d"},
		[]command.ArgDef{name, hash})
	_, _, adoptRefusal := adoptArgs(adopt)
	require.NotNil(t, adoptRefusal)
	assert.Equal(t, `update fleet divergence name edge-01 adopt: unexpected word "ze-match-no-such-word"`, adoptRefusal.Problem())
	revert := mustValidate(t, []string{divergenceClient, extra, leafDivergenceVersion, "d", leafDivergenceHubVersion, "v"},
		[]command.ArgDef{name, hash, hub})
	_, _, _, revertRefusal := revertArgs(revert)
	require.NotNil(t, revertRefusal)
	assert.Equal(t, `request fleet divergence name edge-01 revert: unexpected word "ze-match-no-such-word"`, revertRefusal.Problem())
}

// mustValidate answers ValidateArgs over args and defs, with no pre-matched
// words, failing
// the test on a refusal.
func mustValidate(t *testing.T, args []string, defs []command.ArgDef) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateArgs(args, defs, nil)
	require.NoError(t, err)
	return validated
}

// TestDivergenceReadRefusalKeepsAFixAndNamesOne proves the refusal of a failed
// divergence read: a cause that names its own fix is answered as it is, and any
// other is worded as an unread store whose fix is ze doctor.
//
// VALIDATES: every divergence view refusal carries a fix (ai/rules/user-facing-errors.md).
// PREVENTS: a bare storage error reaching the operator with no fix.
func TestDivergenceReadRefusalKeepsAFixAndNamesOne(t *testing.T) {
	native := opererr.New("show fleet divergence | limit name edge-01: no held copy", "the hub keeps none", "show fleet divergence list")
	assert.Same(t, native, divergenceReadRefusal(pathDivergenceList, fmt.Errorf("reading: %w", native)))

	cause := errors.New("blob: read failed")
	got := divergenceReadRefusal(pathDivergenceList, cause)
	assert.ErrorIs(t, got, cause)
	assert.Equal(t, pathDivergenceList+": the held configurations were not read", got.Problem())
	assert.Equal(t, "ze doctor", got.Fix())
}

// divergenceScopeStore lets edge-op run every divergence command, and read the
// devices named edge-* alone: what a command then hides is the work of its
// device check, never of the command authorization in front of it.
func divergenceScopeStore() *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "edge-divergence",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet divergence.*$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{Default: authz.Allow},
	})
	store.AssignProfiles("edge-op", []string{"edge-divergence"})
	return store
}

// TestDivergenceCommandsHideOtherDevices proves that the four divergence
// commands answer for the devices their caller may read and for no other: the
// list leaves a hidden device out, the show, the adopt and the revert refuse
// it in the words an absent device gets, and a refused decision changes
// nothing, tells no client and is not audited. The caller's own device, and
// every device of a hub with no authorization, are answered as before.
//
// Method: the real dispatcher over a hub that keeps a copy for edge-01 and one
// for core-01, both declared, and an account that may run the four commands
// and read edge-* alone.
// VALIDATES: spec-fleet-ui-6 AC-11 for the divergence commands.
// PREVENTS: an account limited to some devices listing, reading or changing
// the configuration of another one, or learning its name from a refusal.
// MUTATION: drop the caller's scope from any one of the four handlers.
func TestDivergenceCommandsHideOtherDevices(t *testing.T) {
	// The caller may read absent: hidden must be refused as a device that does
	// not exist, not as another one the caller may not read.
	const hidden, absent = deniedFleetDevice, "edge-99"
	held := divergenceHeldRecord(t, adoptHeldConfig)
	fleetStatusStore(t,
		map[string]string{divergenceHeldKey(divergenceClient): held, divergenceHeldKey(hidden): held},
		map[string]string{
			managedhub.ClientConfigKey(divergenceClient): adoptServed,
			managedhub.ClientConfigKey(hidden):           adoptServed,
		})
	store := adoptHub(t)
	require.NoError(t, store.WriteFile(managedhub.ClientConfigKey(hidden), []byte(adoptServed), 0o600))
	require.NoError(t, store.WriteKey(divergenceHeldKey(hidden), []byte(held)))
	var notified, audited []string
	InstallDivergenceTarget(&DivergenceTarget{
		Store:               store,
		ServesClient:        func(name string) bool { return name == divergenceClient || name == hidden },
		NotifyConfigChanged: func(name string) { notified = append(notified, name) },
		RecordAudit: func(entry managedhub.FleetAuditEntry) bool {
			audited = append(audited, entry.Type+" "+entry.Device)
			return true
		},
	})
	t.Cleanup(func() { InstallDivergenceTarget(nil) })

	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: divergenceScopeStore()})
	edge := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}
	open := registryDispatcher(t)
	everyone := &plugindispatch.CommandContext{Server: open, Username: "operator"}

	type listAnswer struct {
		Clients []divergenceRow `json:"clients"`
	}
	names := func(answer listAnswer) []string {
		listed := make([]string, 0, len(answer.Clients))
		for _, row := range answer.Clients {
			listed = append(listed, row.Client)
		}
		return listed
	}
	assert.Equal(t, []string{divergenceClient}, names(decodePipeData[listAnswer](t, server, edge, pathDivergenceList)))
	assert.Equal(t, []string{hidden, divergenceClient}, names(decodePipeData[listAnswer](t, open, everyone, pathDivergenceList)))

	adopt := func(name string) string {
		return "update fleet divergence name " + name + " adopt version " + revertDevice()
	}
	revert := func(name string) string {
		return "request fleet divergence name " + name + " revert version " + revertDevice() + " hub-version " + revertHub()
	}
	for _, line := range []func(string) string{divergenceShowCommand, adopt, revert} {
		refused := func(name string) string {
			resp, _ := server.Dispatcher().Dispatch(edge, line(name)) //nolint:errcheck // the show answers its refusal as an error too; the response is what is judged
			if assert.NotNil(t, resp, line(name)) {
				assert.Equal(t, plugin.StatusError, resp.Status, "%s was answered", line(name))
				return resp.Error
			}
			return ""
		}
		hiddenRefusal, absentRefusal := refused(hidden), refused(absent)
		assert.NotContains(t, absentRefusal, hidden, "a refusal named a device the caller may not see")
		assert.Equal(t,
			strings.ReplaceAll(absentRefusal, absent, "<device>"),
			strings.ReplaceAll(hiddenRefusal, hidden, "<device>"),
			"a hidden device and an absent one must be refused in the same words")
	}
	served, err := store.ReadFile(managedhub.ClientConfigKey(hidden))
	require.NoError(t, err)
	assert.Equal(t, adoptServed, string(served), "a refused adopt changed the configuration of a hidden device")
	record, kept, err := managedhub.ReadHeldRecord(store, hidden)
	require.NoError(t, err)
	if assert.True(t, kept, "a refused adopt removed the copy of a hidden device") {
		_, decided := record.Revert()
		assert.False(t, decided, "a refused revert stored a decision for a hidden device")
	}
	assert.Empty(t, notified, "a refused decision told a client")
	assert.Empty(t, audited, "a refused decision was audited")
	audited = nil

	// The caller's own device is shown, reverted and adopted as before.
	for _, line := range []string{divergenceShowCommand(divergenceClient), revert(divergenceClient), adopt(divergenceClient)} {
		resp, err := server.Dispatcher().Dispatch(edge, line)
		require.NoError(t, err, line)
		require.Equal(t, plugin.StatusDone, resp.Status, "%s: %s", line, resp.Error)
	}
	assert.Equal(t, []string{
		managedhub.FleetAuditDivergenceRevert + " " + divergenceClient,
		managedhub.FleetAuditDivergenceAdopt + " " + divergenceClient,
	}, audited)

	// A command that carries no caller sees no device.
	resp, _ := handleDivergenceShow(nil, divergenceArgs(t)) //nolint:errcheck // the refusal is judged in the response
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status, "a show with no caller was answered")

	// A hub with no authorization lets every account decide for every device.
	resp, err = open.Dispatcher().Dispatch(everyone, adopt(hidden))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status, "%s", resp.Error)
}

// TestDivergenceLocalRoutePropagatesDaemonRefusal proves that when the local
// route queries a running daemon and receives a refusal (such as an RBAC denial),
// it returns that refusal rather than falling back to everyDevice over the store.
//
// VALIDATES: RBAC non-bypass on `show fleet divergence`.
// PREVENTS: local fallback leaking all held configs after a daemon refusal.
func TestDivergenceLocalRoutePropagatesDaemonRefusal(t *testing.T) {
	held := divergenceHeldRecord(t, divergenceClientConfig("10.0.0.2", divergenceHeldSecret))
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	fleetStatusStore(t,
		map[string]string{divergenceHeldKey(divergenceClient): held},
		map[string]string{managedhub.ClientConfigKey(divergenceClient): served},
	)
	rendered := opererr.New(
		pathDivergenceList+": access denied",
		"the operator is not permitted to list fleet divergence",
		"ze config edit",
	).Error()
	refuse := func(string) (string, error) {
		return "", &daemonroute.Refusal{Message: rendered}
	}

	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)

	listAns := command.AnswerLocal(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceListWith(args, refuse, managedhub.FleetDeviceScope{})
	}, validated)
	require.Equal(t, 1, listAns.Code)
	assert.Contains(t, listAns.Diagnostic, "access denied")
	assert.Nil(t, listAns.Payload)

	showAns := command.AnswerLocal(func(args command.ValidatedArgs) command.LocalAnswer {
		return answerDivergenceShowWith(args, refuse, managedhub.FleetDeviceScope{})
	}, divergenceArgs(t))
	require.Equal(t, 1, showAns.Code)
	assert.Contains(t, showAns.Diagnostic, "access denied")
	assert.Nil(t, showAns.Payload)
}

// VALIDATES: spec-fleet-ui-9 AC-1 (divergence), AC-18 (25th decision), WP 4a --
// one adoption makes one divergence-resolution task with person as actor and no
// duplicate config-push task; concurrent adoptions in both return orders produce
// one decision task; failed adoption after write falls back to hub push; revert
// starts a decision task wanting hubVersion; 25th decision and disconnected
// decisions enter Waiting; JSON answers of adopt/revert are unchanged.
func TestDivergenceDecisionTask(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	mem := storage.CreateMemory()
	held := divergenceHeldRecord(t, divergenceClientConfig("10.0.0.2", divergenceHeldSecret))
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey(divergenceClient), []byte(served), 0o600))
	require.NoError(t, mem.WriteKey(divergenceHeldKey(divergenceClient), []byte(held)))
	require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey("edge-02"), []byte(served), 0o600))
	require.NoError(t, mem.WriteKey(divergenceHeldKey("edge-02"), []byte(held)))
	require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey("edge-03"), []byte(served), 0o600))
	require.NoError(t, mem.WriteKey(divergenceHeldKey("edge-03"), []byte(held)))

	srv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: testRoot(t),
		Clock:     clk,
		Store:     mem,
		Listeners: []managedhub.ManagedListener{{
			Addr: "127.0.0.1:0",
			Clients: map[string]string{
				divergenceClient: testHubToken,
				"edge-02":        testHubToken,
				"edge-03":        testHubToken,
			},
		}},
		ReadConfig: func(name string) ([]byte, error) {
			return mem.ReadFile(managedhub.ClientConfigKey(name))
		},
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)

	InstallDivergenceTarget(&DivergenceTarget{
		Store:               mem,
		ServesClient:        srv.Serves,
		NotifyConfigChanged: srv.NotifyConfigChanged,
		RecordAudit:         srv.RecordAudit,
		RunAdopt:            srv.RunDivergenceAdopt,
		RecordRevertTask:    srv.RecordDivergenceRevertTask,
	})
	t.Cleanup(func() { InstallDivergenceTarget(nil) })

	server := registryDispatcher(t)
	aliceCtx := &plugindispatch.CommandContext{Server: server, Username: "alice", Surface: "cli"}
	bobCtx := &plugindispatch.CommandContext{Server: server, Username: "bob", Surface: "web"}

	// 1. Disconnected adoption starts Waiting with person as actor, 1 task, 0 config-push tasks,
	//    and leaves the JSON response fields unchanged.
	heldVer := fleet.VersionHash([]byte(divergenceClientConfig("10.0.0.2", divergenceHeldSecret)))
	servedVer := fleet.VersionHash([]byte(served))
	adoptLine := "update fleet divergence name " + divergenceClient + " adopt version " + heldVer
	resp, err := server.Dispatcher().Dispatch(aliceCtx, adoptLine)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	adoptedJSON, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var adoptedPayload divergenceAdopted
	require.NoError(t, json.Unmarshal(adoptedJSON, &adoptedPayload))
	assert.Equal(t, divergenceClient, adoptedPayload.Client)
	assert.Equal(t, heldVer, adoptedPayload.DeviceVersion)
	require.NoError(t, srv.FlushPushTasks(t.Context()))

	allTasks := srv.Tasks().ListTasks().Tasks
	var decTasks, pushTasks []managedhub.FleetTask
	for i := range allTasks {
		switch allTasks[i].Kind {
		case managedhub.TaskKindDivergenceResolution:
			decTasks = append(decTasks, allTasks[i])
		case managedhub.TaskKindConfigPush:
			pushTasks = append(pushTasks, allTasks[i])
		}
	}
	require.Len(t, decTasks, 1)
	assert.Empty(t, pushTasks, "adopt write consumed notice into decision task")
	assert.Equal(t, "alice", decTasks[0].Actor)
	assert.Equal(t, managedhub.DivergenceActionAdopt, decTasks[0].DivergenceAction)
	assert.Equal(t, managedhub.TaskStateWaiting, decTasks[0].State)
	require.Len(t, decTasks[0].Targets, 1)
	assert.Equal(t, heldVer, decTasks[0].Targets[0].WantedVersion)

	// 2. Two concurrent adoptions on edge-02 in both orders of return: only 1 decision task.
	var wg sync.WaitGroup
	resps := make([]*plugin.Response, 2)
	line02 := "update fleet divergence name edge-02 adopt version " + heldVer
	gate := make(chan struct{})
	for idx, ctx := range []*plugindispatch.CommandContext{aliceCtx, bobCtx} {
		wg.Add(1)
		go runConcurrentAdoptDispatch(&wg, gate, server, ctx, line02, &resps[idx])
	}
	close(gate)
	wg.Wait()
	require.NoError(t, srv.FlushPushTasks(t.Context()))

	okCount := 0
	for _, r := range resps {
		if r != nil && r.Status == plugin.StatusDone {
			okCount++
		}
	}
	assert.Equal(t, 1, okCount)
	edge02Tasks := 0
	edge02Push := 0
	for _, task := range srv.Tasks().ListTasks().Tasks {
		hasEdge02 := false
		for _, target := range task.Targets {
			if target.Device == "edge-02" {
				hasEdge02 = true
				break
			}
		}
		if !hasEdge02 {
			continue
		}
		if task.Kind == managedhub.TaskKindDivergenceResolution {
			edge02Tasks++
		}
		if task.Kind == managedhub.TaskKindConfigPush {
			edge02Push++
		}
	}
	assert.Equal(t, 1, edge02Tasks)
	assert.Equal(t, 0, edge02Push)

	// 3. Error after writing client config under RunDivergenceAdopt falls back to hub config-push task.
	afterErrVer := fleet.VersionHash([]byte(divergenceClientConfig("10.0.0.3", divergenceHeldSecret)))
	taskID, runErr := srv.RunDivergenceAdopt("edge-03", "alice", "cli", func() (string, error) {
		require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey("edge-03"), []byte(divergenceClientConfig("10.0.0.3", divergenceHeldSecret)), 0o600))
		return "", errors.New("adopt failed after write")
	})
	require.Error(t, runErr)
	assert.Empty(t, taskID)
	require.NoError(t, srv.FlushPushTasks(t.Context()))
	var edge03PushWriter string
	var edge03PushWanted string
	for _, task := range srv.Tasks().ListTasks().Tasks {
		if task.Kind != managedhub.TaskKindConfigPush {
			continue
		}
		for _, target := range task.Targets {
			if target.Device == "edge-03" {
				edge03PushWriter = target.Writer
				edge03PushWanted = target.WantedVersion
			}
		}
	}
	assert.Equal(t, "", edge03PushWriter, "fallback push is written by the hub")
	assert.Equal(t, afterErrVer, edge03PushWanted)

	// 4. Revert creates a decision task wanting hubVersion and resolves by version rule.
	require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey(divergenceClient), []byte(served), 0o600))
	require.NoError(t, mem.WriteKey(divergenceHeldKey(divergenceClient), []byte(held)))
	revertLine := "request fleet divergence name " + divergenceClient + " revert version " + heldVer + " hub-version " + servedVer
	revResp, err := server.Dispatcher().Dispatch(bobCtx, revertLine)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, revResp.Status, revResp.Error)
	revJSON, err := json.Marshal(revResp.Data)
	require.NoError(t, err)
	var revPayload divergenceReverted
	require.NoError(t, json.Unmarshal(revJSON, &revPayload))
	assert.Equal(t, servedVer, revPayload.HubVersion)

	var revTask managedhub.FleetTask
	for _, task := range srv.Tasks().ListTasks().Tasks {
		if task.Kind == managedhub.TaskKindDivergenceResolution && task.DivergenceAction == managedhub.DivergenceActionRevert {
			revTask = task
			break
		}
	}
	require.NotEmpty(t, revTask.ID)
	assert.Equal(t, "bob", revTask.Actor)
	assert.Equal(t, servedVer, revTask.DivergenceHubVersion)
	assert.Equal(t, heldVer, revTask.DivergenceDeviceVersion)
	require.NoError(t, srv.Tasks().ApplyPushAnswer(managedhub.PushAnswerEvent{
		Device:  divergenceClient,
		OK:      true,
		Version: servedVer,
		At:      clk.Now(),
	}, nil))
	require.NoError(t, srv.Tasks().Flush(t.Context()))
	gotRev, err := srv.Tasks().GetTask(revTask.ID)
	require.NoError(t, err)
	assert.Equal(t, managedhub.TaskStateSucceeded, gotRev.State)

	// 5. Refused divergence decision starts no task.
	beforeCount := len(srv.Tasks().ListTasks().Tasks)
	badRev, err := server.Dispatcher().Dispatch(bobCtx, "request fleet divergence name "+divergenceClient+" revert version "+heldVer+" hub-version "+heldVer)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, badRev.Status)
	assert.Len(t, srv.Tasks().ListTasks().Tasks, beforeCount)

	// 6. 25th active operator task slot: divergence decision never fails bounds, records Waiting.
	for i := range managedhub.FleetTaskOperatorActiveMax {
		_, sErr := srv.Tasks().StartOperatorTask(managedhub.FleetTaskStartSpec{
			Kind:    managedhub.TaskKindRelayedCommand,
			Actor:   "ops",
			Targets: []managedhub.FleetTaskTargetInput{{Device: "slot-" + strconv.Itoa(i), State: managedhub.TaskTargetRunning}},
		})
		require.NoError(t, sErr)
	}
	t25, err := srv.Tasks().StartDivergenceDecisionTask(managedhub.DivergenceDecisionSpec{
		Device:        divergenceClient,
		Actor:         "carol",
		Action:        managedhub.DivergenceActionRevert,
		DeviceVersion: heldVer,
		HubVersion:    servedVer,
		WantedVersion: servedVer,
		Connected:     true,
	})
	require.NoError(t, err)
	assert.Equal(t, managedhub.TaskStateWaiting, t25.State)
}

func runConcurrentAdoptDispatch(
	wg *sync.WaitGroup,
	gate <-chan struct{},
	server *pluginserver.Server,
	ctx *plugindispatch.CommandContext,
	line string,
	out **plugin.Response,
) {
	defer wg.Done()
	<-gate
	r, _ := server.Dispatcher().Dispatch(ctx, line)
	*out = r
}
