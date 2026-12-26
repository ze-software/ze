package dispatch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/report"
)

// TestEnsureRollbackFailureRaisesEvent proves a parent an ensure-exists chain
// created and then failed to delete is reported on the bus, naming the parent
// path, with the delete command as its fix. Method: a chain built from a
// command tree (create and delete nodes), a creating parent, a failing
// rollback and a failing leaf.
//
// VALIDATES: AC-30 (spec-doctor-coverage-12-plugin-infra).
// PREVENTS: a half-built interface left behind with only a log line.
func TestEnsureRollbackFailureRaisesEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	create := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"created": true}}, nil
	}
	remove := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return nil, errors.New("netlink error: device busy")
	}
	leaf := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return nil, errors.New("unit refused")
	}
	tree := &command.Node{Children: map[string]*command.Node{
		"interface": {Name: "interface", Children: map[string]*command.Node{
			"create": {Name: "create", Children: map[string]*command.Node{
				"dummy": {Name: "dummy", Children: map[string]*command.Node{
					"name": {Name: "name", WireMethod: "test:create-dummy", EnsureExists: "test:delete", Children: map[string]*command.Node{
						"unit": {Name: "unit", WireMethod: "test:unit-add"},
					}},
				}},
			}},
			"delete": {Name: "delete", Children: map[string]*command.Node{
				"name": {Name: "name", WireMethod: "test:delete"},
			}},
		}},
	}}
	chain := BuildEnsureChain(tree, "interface create dummy name unit", map[string]Handler{
		"test:create-dummy": create, "test:delete": remove,
	})
	require.Len(t, chain, 1)

	_, err := WrapWithEnsureChain(leaf, chain)(nil, commandtest.Args())
	require.Error(t, err)

	var found *report.Issue
	for _, issue := range report.Errors(0) {
		if issue.Code == CodeDoctorCommandEnsureRollbackFailed {
			found = &issue
		}
	}
	require.NotNil(t, found, "no ensure-rollback event on the bus: %v", report.Errors(0))
	require.Equal(t, "interface create dummy name", found.Subject)
	require.Contains(t, found.Message, "netlink error: device busy")
	require.Equal(t, "ze interface delete name", found.Fix)
}
