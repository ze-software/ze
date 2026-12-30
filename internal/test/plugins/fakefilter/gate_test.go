package fakefilter

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	gateHeldPrefix  = "10.6.0.0/24"
	gateFailPrefix  = "10.2.0.0/24"
	gateOtherPrefix = "10.7.0.0/24"
)

// gateRoute is one route the gate is asked about.
func gateRoute(prefix string) sdk.FilterRoute {
	return rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: GateFilterName, Direction: "export", Peer: "127.0.0.2",
		Fields: json.RawMessage(`{"prefix":{"ipv4/unicast":["` + prefix + `"]}}`)})
}

// gateIn answers a gate with both settings, whose files are in dir.
func gateIn(dir string) GateTrigger {
	return GateTrigger{
		HoldPrefix: gateHeldPrefix, HeldFile: filepath.Join(dir, "held"), ReleaseFile: filepath.Join(dir, "release"),
		FailPrefix: gateFailPrefix, FailWhileFile: filepath.Join(dir, "fails"), FailedFile: filepath.Join(dir, "failed"),
	}
}

// createFile creates an empty file the gate looks for.
func createFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// awaitGateFile waits until the gate created path.
func awaitGateFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the gate never created %s", path)
}

// gateAnswer is what one call of the gate returned.
type gateAnswer struct {
	out *sdk.FilterUpdateOutput
	err error
}

// running is the stopped answer of a plugin that nobody stops.
func running() bool { return false }

// askHeld asks the gate about the held prefix and returns once it holds it.
func askHeld(t *testing.T, gate GateTrigger, stopped func() bool) <-chan gateAnswer {
	t.Helper()
	answers := make(chan gateAnswer, 1)
	ask := func() {
		route := gateRoute(gateHeldPrefix)
		out, err := gate.evaluate(stopped, &route)
		answers <- gateAnswer{out: out, err: err}
	}
	go ask()
	awaitGateFile(t, gate.HeldFile)
	return answers
}

// requireAccepted fails unless the held call accepted its route.
func requireAccepted(t *testing.T, answers <-chan gateAnswer) {
	t.Helper()
	select {
	case answer := <-answers:
		if answer.err != nil {
			t.Fatalf("the held route got the error %v, want accept", answer.err)
		}
		if answer.out == nil || answer.out.Action != sdk.FilterAccept {
			t.Fatalf("the held route got %+v, want accept", answer.out)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held route never got its answer")
	}
}

// VALIDATES: the gate holds the route of its hold prefix until the release file
// exists, and answers every other route meanwhile.
// PREVENTS: a hold that also stops the routes of the client under test, or a
// route that is held again after the release.
// Method: one call is held, another route is asked about, then the file is made.
func TestGateHoldsOneRouteUntilReleased(t *testing.T) {
	gate := gateIn(t.TempDir())
	answers := askHeld(t, gate, running)

	other := gateRoute(gateOtherPrefix)
	if out, err := gate.evaluate(running, &other); err != nil || out == nil || out.Action != sdk.FilterAccept {
		t.Fatalf("another route during the hold: %+v, error %v, want accept", out, err)
	}
	select {
	case answer := <-answers:
		t.Fatalf("the held route was answered before the release: %+v", answer)
	default:
	}

	createFile(t, gate.ReleaseFile)
	requireAccepted(t, answers)

	if err := os.Remove(gate.HeldFile); err != nil {
		t.Fatal(err)
	}
	again := gateRoute(gateHeldPrefix)
	if out, err := gate.evaluate(running, &again); err != nil || out == nil || out.Action != sdk.FilterAccept {
		t.Fatalf("the prefix after the release: %+v, error %v, want accept", out, err)
	}
	if _, err := os.Stat(gate.HeldFile); !os.IsNotExist(err) {
		t.Fatalf("the prefix was held again after the release (stat: %v)", err)
	}
}

// VALIDATES: a hold that nobody releases ends when Ze stops an internal plugin.
// PREVENTS: a failed test whose daemon cannot stop, because the plugin's Run joins
// the held question and nothing ends it.
// Method: a real SDK plugin over a bridge, which the test closes the way
// process.Process.Stop does. Before that the plugin counts as running, although
// the bridge has no engine that answers its calls.
func TestGateHoldEndsWithThePlugin(t *testing.T) {
	pluginEnd, engineEnd := net.Pipe()
	defer engineEnd.Close() //nolint:errcheck // The bridge carries the test, not this pipe.
	bridge := rpc.NewDirectBridge()
	plugin := sdk.NewWithConn(Name, rpc.NewBridgedConn(pluginEnd, bridge))
	defer plugin.Close() //nolint:errcheck // The bridge is closed already.
	bridge.SetReady()
	if engineClosed(t.Context(), plugin) {
		t.Fatal("the plugin counts as stopped before Ze stopped it")
	}

	answers := askHeld(t, gateIn(t.TempDir()), func() bool { return engineClosed(t.Context(), plugin) })
	bridge.CloseCallbacks()
	requireAccepted(t, answers)
}

// VALIDATES: the gate answers its fail prefix with an error while the file
// exists, reports each such call, and accepts the route again without the file.
// PREVENTS: an accept or a reject in place of the missing answer, which another
// rule of Ze decides.
func TestGateLeavesOneRouteWithoutAnswer(t *testing.T) {
	gate := gateIn(t.TempDir())
	ask := func(prefix string) (*sdk.FilterUpdateOutput, error) {
		route := gateRoute(prefix)
		return gate.evaluate(running, &route)
	}
	if out, err := ask(gateFailPrefix); err != nil || out == nil || out.Action != sdk.FilterAccept {
		t.Fatalf("without the file: %+v, error %v, want accept", out, err)
	}

	createFile(t, gate.FailWhileFile)
	for range 2 {
		if out, err := ask(gateFailPrefix); err == nil {
			t.Fatalf("with the file: answered %+v, want an error", out)
		}
		if err := os.Remove(gate.FailedFile); err != nil {
			t.Fatalf("the call was not reported: %v", err)
		}
	}
	if out, err := ask(gateOtherPrefix); err != nil || out == nil || out.Action != sdk.FilterAccept {
		t.Fatalf("another route with the file: %+v, error %v, want accept", out, err)
	}

	if err := os.Remove(gate.FailWhileFile); err != nil {
		t.Fatal(err)
	}
	if out, err := ask(gateFailPrefix); err != nil || out == nil || out.Action != sdk.FilterAccept {
		t.Fatalf("after the file was removed: %+v, error %v, want accept", out, err)
	}
}

// VALIDATES: a gate that no test configured passes the fast-path contract.
// PREVENTS: a gate that keeps the route or answers the two transports apart.
func TestGateConformance(t *testing.T) {
	gate := GateTrigger{}
	eval := func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
		return gate.evaluate(running, route)
	}
	routes := conformanceRoutes()
	for i := range routes {
		routes[i].Input.Filter = GateFilterName
		routes[i].Input.Direction = "export"
	}
	if !sdk.CheckFilterConformance(t, Name, eval, routes) {
		t.Fatal("the gate breaks the fast-path contract")
	}
}

// VALIDATES: each key of the gate reaches its field, and a group of keys that is
// set in part is refused with the names of a key that is set and one that is not.
// PREVENTS: a hold that no test can see or release.
func TestGateTriggerFrom(t *testing.T) {
	values := map[string]string{
		EnvHoldPrefix: gateHeldPrefix, EnvHoldHeldFile: "held", EnvHoldReleaseFile: "release",
		EnvFailPrefix: gateFailPrefix, EnvFailWhileFile: "fails", EnvFailFailedFile: "failed",
	}
	tr, err := TriggerFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("TriggerFrom: %v", err)
	}
	want := GateTrigger{
		HoldPrefix: gateHeldPrefix, HeldFile: "held", ReleaseFile: "release",
		FailPrefix: gateFailPrefix, FailWhileFile: "fails", FailedFile: "failed",
	}
	if tr.Gate != want {
		t.Fatalf("gate = %+v, want %+v", tr.Gate, want)
	}
	for missing := range values {
		partial := func(key string) string {
			if key == missing {
				return ""
			}
			return values[key]
		}
		if _, err := TriggerFrom(partial); err == nil {
			t.Errorf("TriggerFrom accepted a gate without %s", missing)
		}
	}
}

// VALIDATES: the Stage 1 declaration names the gate as an export filter that
// reads the prefix and fails closed, which refresh-filter-without-answer.ci
// relies on.
// PREVENTS: a gate that a chain cannot name, or one whose missing answer lets
// the route through.
func TestGateDeclaration(t *testing.T) {
	decls := FilterDecls()
	at := slices.IndexFunc(decls, func(decl sdk.FilterDecl) bool { return decl.Name == GateFilterName })
	if at < 0 {
		t.Fatalf("no declaration named %s in %+v", GateFilterName, decls)
	}
	decl := decls[at]
	if decl.Direction != sdk.FilterExport {
		t.Fatalf("direction = %v, want export", decl.Direction)
	}
	if decl.OnError != sdk.OnErrorReject {
		t.Fatalf("on-error = %v, want reject", decl.OnError)
	}
	if !slices.Equal(decl.Reads, []string{fieldPrefix}) {
		t.Fatalf("reads = %q, want [%q]", decl.Reads, fieldPrefix)
	}
}
