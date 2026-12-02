package rib

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

const routeAttributeFixture = `{"routes":[{"peer":"192.0.2.1","prefix":"203.0.113.0/24","local-preference":{"value":125,"optional":false,"partial":false,"transitive":true}}]}`

func TestRouteTableProjectsAttributeValues(t *testing.T) {
	for _, format := range []string{"text", "table"} {
		t.Run(format, func(t *testing.T) {
			_, render, failure := command.ProcessPipesDefaultFormatChecked(
				cmdRibShow+" | display prefix local-preference | "+format, "")
			if failure != "" {
				t.Fatal(failure)
			}
			answer := render(routeAttributeFixture)
			if !strings.Contains(answer, "local-preference") || !strings.Contains(answer, "125") {
				t.Fatalf("table did not show the local preference: %q", answer)
			}
			if strings.Contains(answer, "optional") || strings.Contains(answer, "transitive") {
				t.Fatalf("table expanded the attribute flags: %q", answer)
			}
		})
	}
}

func TestRouteJSONKeepsAttributeFlagObject(t *testing.T) {
	_, render, failure := command.ProcessPipesDefaultFormatChecked(cmdRibShow+" | json", "")
	if failure != "" {
		t.Fatal(failure)
	}
	var routes []struct {
		LocalPreference map[string]any `json:"local-preference"`
	}
	if err := json.Unmarshal([]byte(render(routeAttributeFixture)), &routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("expected one route, got %d", len(routes))
	}
	localPref := routes[0].LocalPreference
	if localPref["value"] != float64(125) || localPref["transitive"] != true {
		t.Fatalf("local-preference JSON lost its value or flags: %v", localPref)
	}
}
