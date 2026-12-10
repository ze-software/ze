// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- show ddos surface
//
// The observe plugin runs in-process (plugins are goroutines), so the show
// handlers read the live incident ring directly from the process-global store
// published in register.go. Mirrors the anomaly/detect show surface.

package observe

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowDdos  = "show ddos"
	wireShowDdos = "ze-ddos:show-ddos"

	pipeOpStatus  = "status"
	pipeOpSummary = "summary"
	pipeOpGet     = "get"

	aliasIncidents = "incidents"

	fixShowDdosStatus    = "show ddos | status"
	fixShowDdosIncidents = "show ddos | incidents"

	// fieldEnabled is the payload key that says whether ddos observation is running.
	fieldEnabled        = "enabled"
	fieldActiveAttacks  = "active-attacks"
	fieldIncidentsCount = "incidents-count"
	// fieldIncidents is the payload key that carries the incident ring newest-first.
	fieldIncidents = "incidents"
)

func init() {
	// Confine `show ddos` shape, columns, aliases, and pipes so child subjects
	// (`show ddos local`, `show ddos flowspec`) never inherit parent declarations.
	command.RegisterChildBoundary(cmdShowDdos, nil)

	command.RegisterShape([]string{cmdShowDdos}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowDdos}, command.ColumnOrder{
		fieldEnabled, fieldActiveAttacks, fieldIncidentsCount, fieldIncidents,
	})
	command.RegisterAddressFields([]string{cmdShowDdos})
	command.RegisterPipeFilters([]string{cmdShowDdos},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "Show DDoS observation health and active attack counts",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show compact DDoS observation summary",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpGet,
			Description: "Extract a field or the recent incident ring from the DDoS overview",
			Argument:    command.ArgText,
		},
	)
	command.RegisterAliases([]string{cmdShowDdos},
		command.Alias{
			Name:        aliasIncidents,
			Description: "Show the recent DDoS incident ring (newest first)",
			Expansion:   "get incidents",
		},
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: wireShowDdos,
			Handler:    handleShowDdos,
		},
	)
}

// handleShowDdos answers bare `show ddos` (rich overview with status counts and
// recent incident ring), `| status`, `| summary`, and `| get <field>` (including
// the `| incidents` alias). Retired positional `status` / `incidents` arguments
// are refused with pipe guidance.
func handleShowDdos(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if tokens := validated.Tokens(); len(tokens) > 0 {
		return refuseShowDdosExtraArgs(tokens), nil
	}

	ops := validated.PipeOperations()
	hasStatus := command.HasPipeOperation(ops, pipeOpStatus)
	hasSummary := command.HasPipeOperation(ops, pipeOpSummary)
	if hasStatus && hasSummary {
		return plugin.OperatorErrorResponse(opererr.New(
			"show ddos: conflicting view pipe operations",
			"choose either | status or | summary, not both",
			fixShowDdosStatus,
		)), nil
	}

	s := activeStore.Load()
	enabled := s != nil
	activeAttacks := 0
	incidentsCount := 0
	incidentsList := []incident{}
	if s != nil {
		activeAttacks = s.activeCount()
		incidentsCount = s.count()
		incidentsList = s.list()
	}

	if getPaths := command.PipeGetPaths(ops); len(getPaths) > 0 {
		return showDdosGetBranch(getPaths[0], enabled, activeAttacks, incidentsCount, incidentsList), nil
	}

	if hasStatus {
		return ddosStatusResponse(enabled, activeAttacks, incidentsCount), nil
	}
	if hasSummary {
		return ddosStatusResponse(enabled, activeAttacks, incidentsCount), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldEnabled:        enabled,
			fieldActiveAttacks:  activeAttacks,
			fieldIncidentsCount: incidentsCount,
			fieldIncidents:      incidentsList,
		},
	}, nil
}

func ddosStatusResponse(enabled bool, activeAttacks, incidentsCount int) *plugin.Response {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldEnabled:        enabled,
			fieldActiveAttacks:  activeAttacks,
			fieldIncidentsCount: incidentsCount,
		},
	}
}

func showDdosGetBranch(path string, enabled bool, activeAttacks, incidentsCount int, incidentsList []incident) *plugin.Response {
	switch strings.ToLower(strings.TrimSpace(path)) {
	case fieldIncidents:
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				fieldEnabled:   enabled,
				fieldIncidents: incidentsList,
			},
		}
	case fieldEnabled:
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldEnabled: enabled},
		}
	case fieldActiveAttacks:
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldActiveAttacks: activeAttacks},
		}
	case fieldIncidentsCount:
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldIncidentsCount: incidentsCount},
		}
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			"show ddos: unknown branch "+path,
			"valid show ddos branches: enabled, active-attacks, incidents-count, incidents",
			fixShowDdosIncidents,
		))
	}
}

func refuseShowDdosExtraArgs(tokens []string) *plugin.Response {
	switch strings.ToLower(tokens[0]) {
	case pipeOpStatus:
		return plugin.OperatorErrorResponse(opererr.New(
			"show ddos status is retired",
			"inspect DDoS observation health through | status",
			fixShowDdosStatus,
		))
	case aliasIncidents:
		return plugin.OperatorErrorResponse(opererr.New(
			"show ddos incidents is retired",
			"inspect the DDoS incident ring through | incidents or | get incidents",
			fixShowDdosIncidents,
		))
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			"show ddos: unexpected positional argument",
			"show ddos takes no positional arguments; select a view with pipes",
			fixShowDdosStatus,
		))
	}
}
