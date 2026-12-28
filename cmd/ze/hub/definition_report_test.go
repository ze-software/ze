// Design: docs/architecture/core-design.md -- reporting startup exclusions
// Related: service_not_started.go -- the runtime doctor record

package hub

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	groupProblem = `policy address-group bad cidr "10.0.0.1/24" has host bits set`
	groupWhy     = "This prefix matches network 10.0.0.0/24; write its network address explicitly."
	groupFix     = "delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24"
)

func rejectedDefinition() zeconfig.ExcludedBlock {
	return zeconfig.ExcludedBlock{
		Path:       "policy/address-group[bad]",
		Service:    "address group bad",
		Cause:      opererr.New(groupProblem, groupWhy, groupFix),
		Definition: true,
		Key:        "bad",
	}
}

// VALIDATES: a definition keeps its original refusal on all three surfaces.
// PREVENTS: reporting a definition as if it were a stopped service.
func TestDefinitionBlockReport(t *testing.T) {
	checkDefinitionReport(t, rejectedDefinition(), groupProblem,
		"the address group bad is left out; ze and its other services keep running")
}

// VALIDATES: the service names the excluded definition and gives its repair.
// PREVENTS: telling the operator to correct an otherwise valid service block.
func TestDefinitionCausedBlockReport(t *testing.T) {
	group := rejectedDefinition()
	service := zeconfig.ExcludedBlock{
		Path:    "fixture/svc",
		Service: "fixture service",
		Cause:   errors.New("fixture/svc/allow names @bad"),
		LeftOut: &group,
	}
	checkDefinitionReport(t, service,
		"The fixture service cannot start: `fixture svc` names @bad, the address group this start left out.",
		"the fixture service is not started; ze and its other services keep running")
}

func checkDefinitionReport(t *testing.T, block zeconfig.ExcludedBlock, problem, effect string) {
	t.Helper()
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	const fix = groupFix + ", then restart ze"
	down := excludedBlockReport(block, "/etc/ze/ze.conf", hubFollowed{})
	require.Equal(t, effect, down.effect)
	require.Equal(t, problem, down.problem.Problem())
	require.Equal(t, groupWhy, down.problem.Why())
	require.Equal(t, fix, down.problem.Fix())

	var logged, console bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	reportServiceNotStarted(log, &console, down)
	require.Contains(t, logged.String(), "code="+codeDoctorServiceNotStarted)
	require.Contains(t, logged.String(), effect)
	require.Contains(t, logged.String(), fix)
	require.Contains(t, console.String(), problem)
	require.Contains(t, console.String(), groupWhy)
	require.Contains(t, console.String(), fix)
	require.NotContains(t, console.String(), "ze config validate")
	diags := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	require.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
	require.Equal(t, diagnostic.SeverityError, diags[0].Severity)
	require.Equal(t, problem+" "+groupWhy+"; "+effect, diags[0].Message)
	require.Equal(t, fix, diags[0].Fix)
}

// VALIDATES: unrelated service failures keep their existing report and evidence.
// PREVENTS: treating every exclusion as a definition or losing the service's fix.
func TestExcludedServiceKeepsReport(t *testing.T) {
	const configPath = "/etc/ze/ze.conf"
	block := zeconfig.ExcludedBlock{
		Path:    "environment/web",
		Service: serviceNameWeb,
		Cause:   errors.New("certificate not found"),
	}
	down := excludedBlockReport(block, configPath, hubFollowed{})
	require.Equal(t, "the web server is not started; ze and its other services keep running", down.effect)
	require.Equal(t, "Correct `environment web` as `ze config validate /etc/ze/ze.conf` reports, then restart ze.", down.problem.Fix())
	require.ErrorIs(t, down.problem, block.Cause)
}

// VALIDATES: a schema error without a command directs validation to the definition.
// PREVENTS: redacted failures pointing at the service that references the name.
func TestDefinitionRedactedReport(t *testing.T) {
	group := rejectedDefinition()
	group.Cause = errors.New("sensitive value redacted")
	down := excludedBlockReport(group, "/etc/ze/ze.conf", hubFollowed{})
	require.Equal(t, "the address group bad is left out; ze and its other services keep running", down.effect)
	require.ErrorContains(t, down.problem, "sensitive value redacted")
	require.Contains(t, down.problem.Fix(), "Correct `policy address-group bad`")
}
