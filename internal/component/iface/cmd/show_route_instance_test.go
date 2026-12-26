package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// VALIDATES: spec-vrf-4a AC-12 -- `show network instance red route` and `... route
// lookup` answer from the table of red, the bare commands from the main table, and both
// commands declare that they answer in an instance.
// PREVENTS: a command that takes the instance form and answers for the default one, and
// an unknown instance answered with the routes of the main table.
//
// MUTATION: have routeInstance return networkinstance.Ref{} and nil at once, or take
// RegisterInstanceCommand out of either init.
func TestRouteCommandsAnswerInInstance(t *testing.T) {
	backend := &instanceroutes.Backend{Routes: map[string][]iface.KernelRoute{
		networkinstance.DefaultName: {{Destination: "198.51.100.0/24", Device: "main0"}},
		"red":                       {{Destination: "198.51.100.0/24", Device: "red0"}},
	}}
	instanceroutes.Load(t, backend, "red")

	for _, path := range []string{"show route", "show route lookup"} {
		if !command.AnswersInInstance(path) {
			t.Errorf("%s does not declare that it answers in an instance", path)
		}
	}

	handlers := map[string]func(*plugindispatch.CommandContext) (*plugin.Response, error){
		"show route": func(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
			return handleShowRoute(ctx, commandtest.Args())
		},
		"show route lookup": func(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
			return handleRouteLookup(ctx, commandtest.Args("198.51.100.7"))
		},
	}
	for name, handle := range handlers {
		for instance, want := range map[string]string{"": "main0", "red": "red0"} {
			response, err := handle(&plugindispatch.CommandContext{Instance: instance})
			if err != nil {
				t.Fatal(err)
			}
			if response.Status != plugin.StatusDone {
				t.Fatalf("%s in %q: %s", name, instance, response.Error)
			}
			answer, err := json.Marshal(response.Data)
			if err != nil {
				t.Fatal(err)
			}
			for _, device := range []string{"main0", "red0"} {
				if got := strings.Contains(string(answer), device); got != (device == want) {
					t.Errorf("%s in %q names %s = %v: %s", name, instance, device, got, answer)
				}
			}
		}
		response, err := handle(&plugindispatch.CommandContext{Instance: "green"})
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != plugin.StatusError || !strings.Contains(response.Error, "green") {
			t.Errorf("%s in an unknown instance: status %s, error %q", name, response.Status, response.Error)
		}
	}
}
