package cli

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	_ "github.com/ze-software/ze/internal/component/iface/cmd" // registers the daemon RPCs compared here
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// showBackend answers ListInterfaces and GetInterface from a fixed set, so the
// test knows what the producer holds. Every other Backend method is the nil
// embedded interface: a route that reached one would panic the test.
type showBackend struct {
	ifacepkg.Backend
	ifs []ifacepkg.InterfaceInfo
}

func (b *showBackend) ListInterfaces() ([]ifacepkg.InterfaceInfo, error) {
	return append([]ifacepkg.InterfaceInfo(nil), b.ifs...), nil
}

func (b *showBackend) GetInterface(name string) (*ifacepkg.InterfaceInfo, error) {
	for i := range b.ifs {
		if b.ifs[i].Name == name {
			info := b.ifs[i]
			return &info, nil
		}
	}
	// The Backend contract: an absent device answers an error wrapping
	// ErrInterfaceNotFound, which the show interface producer refuses by name.
	return nil, fmt.Errorf("%w: %s", ifacepkg.ErrInterfaceNotFound, name)
}

func (b *showBackend) Close() error { return nil }

// TestShowInterfaceOneProducer proves AC-14 for show interface: the local
// route (`ze show interface`, whose `| json` replaced the retired
// `ze interface show --json`) and the daemon RPC (ze-iface:show-interface,
// bare and with `| limit name <n> | extensive`) answer from one producer,
// iface.ListInterfaces and iface.GetInterface.
//
// Method: load a backend holding interfaces no host has, then compare the
// local route's payload with the daemon payload, for the list and for one
// interface. The local side enters below the handler's kernel-backend load
// (judgeShowInterface, then answerShowInterface), as the daemon handler
// enters below the daemon's backend load, so both read the loaded backend: a
// route that read anything else would answer the host's interfaces, or none,
// and differ.
func TestShowInterfaceOneProducer(t *testing.T) {
	backend := &showBackend{ifs: []ifacepkg.InterfaceInfo{
		{Name: "one-producer-a", Index: 901, Type: "dummy", State: "up", MTU: 1500, MAC: "02:00:00:00:09:01"},
		{Name: "one-producer-b", Index: 902, Type: "veth", State: "down", MTU: 9000},
	}}
	const name = "one-producer-test"
	if err := ifacepkg.RegisterBackend(name, func() (ifacepkg.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	// The package's init loads the kernel backend, and the parallel tests
	// (TestCmdShowSuccess) run after this serial one and read it: put it back.
	previous := ifacepkg.ActiveBackendName()
	if err := ifacepkg.LoadBackend(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if previous == "" {
			if err := ifacepkg.CloseBackend(); err != nil {
				t.Errorf("close backend: %v", err)
			}
			return
		}
		if err := ifacepkg.LoadBackend(previous); err != nil {
			t.Errorf("restore backend %q: %v", previous, err)
		}
	})

	noArgDefs(t)
	daemonList := unwrapInterfacesEnvelope(t, callShowInterfaceRPC(t, nil), false)
	localList := captureShow(t, false)
	if daemonList != localList {
		t.Errorf("show interface differs:\ndaemon %s\nlocal  %s", daemonList, localList)
	}

	daemonOne := unwrapInterfacesEnvelope(t, callShowInterfaceRPC(t, []command.PipeOperation{
		{Name: "limit", Args: []string{"name", "one-producer-a"}},
		{Name: "extensive"},
	}), true)
	localOne := captureShow(t, true, "one-producer-a", "|", "extensive")
	if daemonOne != localOne {
		t.Errorf("show interface one-producer-a differs:\ndaemon %s\nlocal  %s", daemonOne, localOne)
	}
}

// unwrapInterfacesEnvelope verifies the daemon payload carries the named
// `{"interfaces": [...]}` envelope and returns the compact JSON of the list
// (or its single element when single is true) for comparison against the
// local route's payload (captureShow).
func unwrapInterfacesEnvelope(t *testing.T, raw string, single bool) string {
	t.Helper()
	var env map[string][]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("daemon payload %s is not a named envelope object: %v", raw, err)
	}
	items, ok := env["interfaces"]
	if !ok {
		t.Fatalf("daemon payload %s lacks interfaces key", raw)
	}
	if !single {
		return compactJSON(t, items)
	}
	if len(items) != 1 {
		t.Fatalf("daemon single-interface payload has %d elements, want 1: %s", len(items), raw)
	}
	return compactJSON(t, items[0])
}

// showInterfaceWire is the wire method of the daemon's `show interface`
// handler.
const showInterfaceWire = "ze-iface:show-interface"

// callShowInterfaceRPC runs the registered daemon handler of `show interface`
// and answers its payload re-encoded as compact JSON.
func callShowInterfaceRPC(t *testing.T, pipes []command.PipeOperation) string {
	t.Helper()
	const wire = showInterfaceWire
	for _, rpc := range plugindispatch.AllBuiltinRPCs() {
		if rpc.WireMethod != wire {
			continue
		}
		resp, err := rpc.Handler(nil, commandtest.Args().WithPipeOperations(pipes))
		if err != nil {
			t.Fatalf("%s: %v", wire, err)
		}
		if resp.Status != plugin.StatusDone {
			t.Fatalf("%s: status %q: %s", wire, resp.Status, resp.Error)
		}
		return compactJSON(t, resp.Data)
	}
	t.Fatalf("%s: no builtin RPC registered", wire)
	return ""
}

// captureShow answers the payload the local `show interface` handler gives for
// the words typed after the command (`ze show interface <args>`), judged as
// the local route judges them, unwrapped as unwrapInterfacesEnvelope does the
// daemon's. It is the JSON the retired `ze interface show --json` printed,
// now rendered by `| json` on that route. It runs showInterfaceLocal's steps
// below its kernel-backend load (judgeShowInterface, answerShowInterface), so
// the answer comes from the backend the test loaded.
func captureShow(t *testing.T, single bool, args ...string) string {
	t.Helper()
	query, refusal := judgeShowInterface(judgedShowInterface(t, args...))
	if refusal != nil {
		t.Fatalf("show interface %q refused: %v", args, refusal)
	}
	answer := answerShowInterface(query)
	if answer.Code != 0 {
		t.Fatalf("show interface %q exit %d: %s", args, answer.Code, answer.Diagnostic)
	}
	return unwrapInterfacesEnvelope(t, compactJSON(t, answer.Payload), single)
}

func compactJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
