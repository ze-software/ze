package support

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// offlineHost is a router whose kernel holds VRF devices.
type offlineHost struct {
	instanceroutes.Backend
	iface.InstanceBackend
	devices []iface.InstanceDevice
	unread  error
	// listed counts the reads of the devices.
	listed int
}

func (h *offlineHost) ListInstanceDevices() ([]iface.InstanceDevice, error) {
	h.listed++
	return h.devices, h.unread
}

// ListInterfaces answers no interface.
func (h *offlineHost) ListInterfaces() ([]iface.InterfaceInfo, error) { return nil, nil }

// ListNeighbors answers no neighbor.
func (h *offlineHost) ListNeighbors(int) ([]iface.NeighborInfo, error) { return nil, nil }

// currentHost is what every backend of registerOfflineHost answers.
var currentHost *offlineHost

// registerOfflineHost makes host the answer of the interface backend name, loads nothing,
// and publishes no instance, as in the operator's own process. The test MUST NOT be
// parallel: the backends and the instances belong to the process.
func registerOfflineHost(t *testing.T, name string, host *offlineHost) {
	t.Helper()
	currentHost = host
	if !slices.Contains(iface.RegisteredBackends(), name) {
		if err := iface.RegisterBackend(name, func() (iface.Backend, error) { return currentHost, nil }); err != nil {
			t.Fatal(err)
		}
	}
	published := networkinstance.GetRegistry()
	networkinstance.SetRegistry(nil)
	t.Cleanup(func() { networkinstance.SetRegistry(published) })
	if err := iface.CloseBackend(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Errorf("close the interface backend: %v", err)
		}
	})
}

// newOfflineHost is a router with the instance red, and a VRF device that is not Ze's.
func newOfflineHost() *offlineHost {
	return &offlineHost{
		Routes: map[string][]iface.KernelRoute{
			networkinstance.DefaultName: {{Device: "main0"}},
			"red":                       {{Device: "red0"}, {Device: "red1"}},
		},
		Fail: map[string]error{},
		devices: []iface.InstanceDevice{
			{Name: "red", Alias: vrfnet.OwnedAliasPrefix + "red", Table: 1001},
			{Name: "hand", Table: 1002},
		},
	}
}

// typedRoutesModule runs `ze request support archive --module routes` as the shell of the
// router does, and answers the result of the module and its file in the archive.
func typedRoutesModule(t *testing.T) (ModuleResult, map[string]any) {
	t.Helper()
	answer := command.AnswerLocal(Answer, commandtest.Args("--module", "routes", "--output", t.TempDir()))
	archive, isArchive := answer.Payload.(ArchiveAnswer)
	if !isArchive {
		t.Fatalf("the command answered %T: %s", answer.Payload, answer.Diagnostic)
	}
	content, err := os.ReadFile(archive.ArchivePath)
	if err != nil {
		t.Fatal(err)
	}
	var module map[string]any
	if err := json.Unmarshal(tarEntries(t, content)["routes.json"], &module); err != nil {
		t.Fatal(err)
	}
	return archive.Modules["routes"], module
}

// VALIDATES: spec-vrf-4a AC-12 -- the archive typed on the router has a block for each
// instance, which it finds from the VRF devices that Ze made. When these cannot be read,
// the module says why beside the default routes.
// PREVENTS: an archive that has the routes of no instance and does not say so, because no
// running config is published in the operator's own process.
//
// MUTATION: take Offline out of the options in Answer, or the test of unread out of
// collectRoutes.
func TestTypedArchiveHasRoutesOfInstances(t *testing.T) {
	const name = "support-offline-test"
	host := newOfflineHost()
	registerOfflineHost(t, name, host)
	if err := iface.LoadBackend(name); err != nil {
		t.Fatal(err)
	}

	result, module := typedRoutesModule(t)
	if !result.Collected || module[keyCount] != float64(1) {
		t.Errorf("the default block: %+v %v", result, module)
	}
	blocks, _ := module["instances"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("instances = %v, want red alone", module["instances"])
	}
	red, _ := blocks[0].(map[string]any)
	if red["instance"] != "red" || red["table"] != float64(1001) || red[keyCount] != float64(2) {
		t.Errorf("block of red = %v", red)
	}

	host.unread = errors.New("the list of the links failed")
	result, module = typedRoutesModule(t)
	if !result.Collected || module[keyCount] != float64(1) {
		t.Errorf("the unread instances cost the default block: %+v %v", result, module)
	}
	why, _ := module[keyInstancesError].(string)
	if !strings.Contains(why, host.unread.Error()) {
		t.Errorf("%s = %q, want the cause", keyInstancesError, why)
	}

	host.Fail[networkinstance.DefaultName] = errors.New("the main table cannot be read")
	result, _ = typedRoutesModule(t)
	if result.Collected {
		t.Error("the module that read nothing says that it was collected")
	}
	for _, want := range []string{"the main table cannot be read", host.unread.Error()} {
		if !strings.Contains(result.Error, want) {
			t.Errorf("the error of the module lacks %q: %s", want, result.Error)
		}
	}
}

// VALIDATES: the daemon takes the instances from its running config, and looks for no
// device.
// PREVENTS: a device that the config no longer has, collected as an instance.
//
// MUTATION: take the test of Offline out of routeInstances.
func TestDaemonArchiveReadsNoDevice(t *testing.T) {
	const name = "support-offline-test"
	host := newOfflineHost()
	registerOfflineHost(t, name, host)
	if err := iface.LoadBackend(name); err != nil {
		t.Fatal(err)
	}
	module := collectedRoutes(t)
	if module["instances"] != nil {
		t.Errorf("instances = %v, and the running config has none", module["instances"])
	}
	if host.listed != 0 {
		t.Errorf("the daemon listed the VRF devices %d times", host.listed)
	}
}

// VALIDATES: the blocks share one budget, and the default instance takes from it first. A
// block that the budget cut or emptied says so, and an instance with no route does not.
// PREVENTS: an archive whose memory grows with the number of instances, and an instance
// that seems to have no route because the others had many.
//
// MUTATION: give each routeBlock of collectRoutes a budget of its own, or read with *left
// in place of limit in routeBlock.
func TestRoutesModuleSharesOneBudget(t *testing.T) {
	backend := &instanceroutes.Backend{Routes: map[string][]iface.KernelRoute{
		networkinstance.DefaultName: make([]iface.KernelRoute, routesMax-1),
		"blue":                      make([]iface.KernelRoute, 3),
		"red":                       make([]iface.KernelRoute, 2),
	}}
	instanceroutes.Load(t, backend, "blue", "green", "red")

	module := collectedRoutes(t)
	if module[keyCount] != routesMax-1 || module["truncated"] != nil {
		t.Errorf("the default block has %v routes, truncated %v", module[keyCount], module["truncated"])
	}
	blocks, _ := module["instances"].([]map[string]any)
	if len(blocks) != 3 {
		t.Fatalf("%d blocks, want blue, green and red", len(blocks))
	}
	for i, want := range []struct {
		instance  string
		count     int
		truncated any
	}{{"blue", 1, true}, {"green", 0, nil}, {"red", 0, true}} {
		block := blocks[i]
		if block["instance"] != want.instance || block[keyCount] != want.count || block["truncated"] != want.truncated {
			t.Errorf("block %v: %v routes, truncated %v, want %+v",
				block["instance"], block[keyCount], block["truncated"], want)
		}
	}
}

// VALIDATES: with no named instance a full table is cut at routesMax and says so.
// PREVENTS: another output on a router that has no instance.
//
// MUTATION: take the assignment of "limit" out of routeBlock.
func TestRoutesModuleCutsTheDefaultBlock(t *testing.T) {
	instanceroutes.Load(t, &instanceroutes.Backend{Routes: map[string][]iface.KernelRoute{
		networkinstance.DefaultName: make([]iface.KernelRoute, routesMax+1),
	}})
	module := collectedRoutes(t)
	if module[keyCount] != 50000 || module["truncated"] != true || module["limit"] != 50000 {
		t.Errorf("%v routes, truncated %v, limit %v", module[keyCount], module["truncated"], module["limit"])
	}
	if module["instances"] != nil {
		t.Errorf("instances = %v on a router that has none", module["instances"])
	}
}
