package support

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

func collectedRoutes(t *testing.T) map[string]any {
	t.Helper()
	collected, err := collectRoutes(&collectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	module, isMap := collected.(map[string]any)
	if !isMap {
		t.Fatalf("the routes module is a %T", collected)
	}
	return module
}

// VALIDATES: spec-vrf-4a AC-12 -- the support bundle has the routes of the default
// instance where they always were, and one block for each named instance. A block that
// cannot be read holds its error, and the others are there.
// PREVENTS: a bundle of a router with instances that lacks their routes without a word,
// and one failed read that costs the whole module.
//
// MUTATION: return at the first error of routeBlock in collectRoutes, or pass
// networkinstance.Ref{} in its loop.
func TestCollectRoutesOfInstances(t *testing.T) {
	backend := &instanceroutes.Backend{
		Routes: map[string][]iface.KernelRoute{
			networkinstance.DefaultName: {{Device: "main0"}},
			"red":                       {{Device: "red0"}, {Device: "red1"}},
		},
		Fail: map[string]error{"blue": errors.New("the table of blue cannot be read")},
	}
	instanceroutes.Load(t, backend, "blue", "red")

	module := collectedRoutes(t)
	if module[keyCount] != 1 {
		t.Errorf("count of the default instance = %v, want 1", module[keyCount])
	}
	blocks, isList := module["instances"].([]map[string]any)
	if !isList || len(blocks) != 2 {
		t.Fatalf("instances = %v, want blue and red", module["instances"])
	}
	blue, red := blocks[0], blocks[1]
	if blue["instance"] != "blue" || blue[keyBlockError] != "the table of blue cannot be read" {
		t.Errorf("block of blue = %v", blue)
	}
	if _, listed := blue["routes"]; listed {
		t.Errorf("the block of blue, which was not read, lists routes: %v", blue)
	}
	if red["instance"] != "red" || red["table"] != uint32(1002) || red[keyCount] != 2 {
		t.Errorf("block of red = %v", red)
	}

	backend.Fail[networkinstance.DefaultName] = errors.New("the main table cannot be read")
	module = collectedRoutes(t)
	if module[keyBlockError] != "the main table cannot be read" {
		t.Errorf("the failed default block = %v", module)
	}
	if blocks, _ := module["instances"].([]map[string]any); len(blocks) != 2 {
		t.Errorf("a failed default block stopped the others: %v", module)
	}
}

// VALIDATES: with no named instance the module is what it was: no "instances", and a
// failed read fails the module.
// PREVENTS: a changed bundle on a router that has no instance.
//
// MUTATION: take the test of len(named) out of collectRoutes.
func TestCollectRoutesWithoutInstances(t *testing.T) {
	backend := &instanceroutes.Backend{Fail: map[string]error{}}
	instanceroutes.Load(t, backend)
	if module := collectedRoutes(t); module["instances"] != nil || module[keyCount] != 0 {
		t.Errorf("module = %v, want the default block alone", module)
	}
	unread := errors.New("the main table cannot be read")
	backend.Fail[networkinstance.DefaultName] = unread
	if _, err := collectRoutes(&collectOptions{}); !errors.Is(err, unread) {
		t.Errorf("a failed read answered %v", err)
	}
}
