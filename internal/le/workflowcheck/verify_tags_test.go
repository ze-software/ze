// Design: docs/architecture/testing/ci-workflows.md -- which pushes start the merge gate
// Related: workflowcheck_test.go -- the other pins on verify.yml

package workflowcheck

import (
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// VALIDATES: a pushed tag that starts with vpp- starts no verify run, while a
// push to any branch, any other tag, a pull request and a manual start each do.
// PREVENTS: hours of checks on code that was checked already, each time VPP's
// files are published, and a tag filter that silently ends the runs of branches:
// GitHub starts none for them when `push` filters tags alone.
func TestVPPTagStartsNoVerifyRun(t *testing.T) {
	var workflow struct {
		On map[string]yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(workflowSource(t, "verify.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	for _, trigger := range []string{"push", "pull_request", "workflow_dispatch"} {
		if _, ok := workflow.On[trigger]; !ok {
			t.Errorf("verify.yml no longer starts on %s", trigger)
		}
	}
	pullRequest := workflow.On["pull_request"]
	if len(pullRequest.Content) != 0 {
		t.Error("verify.yml filters pull requests, and each one has to start it")
	}

	push := workflow.On["push"]
	filters := map[string][]string{}
	if err := push.Decode(&filters); err != nil {
		t.Fatal(err)
	}
	// ** also matches a slash, and * does not.
	if !slices.Equal(filters["branches"], []string{"**"}) {
		t.Errorf("push.branches = %q, want every branch, written as **", filters["branches"])
	}
	if !slices.Equal(filters["tags-ignore"], []string{"vpp-**"}) {
		t.Errorf("push.tags-ignore = %q, want vpp-** alone", filters["tags-ignore"])
	}
	for filter := range filters {
		if filter != "branches" && filter != "tags-ignore" {
			t.Errorf("push also filters on %s, which leaves pushes unverified", filter)
		}
	}
}
