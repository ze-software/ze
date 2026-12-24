// Design: docs/architecture/web-workbench-pages.md -- IP Routes page
// Related: workbench_table.go -- Reusable table component
// Related: page_ip_addresses.go -- IP Addresses page (sibling)

package web

import (
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// routeDisplayLimit caps the number of routes shown in the web UI to prevent
// unbounded memory usage on full-DFZ boxes.
const routeDisplayLimit = 1000

// routeFlag computes the flag string for a route row.
// A = active (always for kernel routes), S = static, B = bgp,
// C = connected (kernel), D = dynamic (non-static).
func routeFlag(route iface.KernelRoute) (string, string) {
	// enumeration: exempt (these are kernel route protocol names, not plugin names)
	switch route.Protocol {
	case "static":
		return "A S", ""
	case segBGP:
		return "A B", ""
	case "kernel":
		return "A C", flagClassGreen
	default:
		return "A D", ""
	}
}

// buildRouteTableData constructs a WorkbenchTableData from kernel routes.
func buildRouteTableData(routes []iface.KernelRoute, filterProtocol string) WorkbenchTableData {
	columns := []WorkbenchTableColumn{
		{Key: "destination", Label: "Destination", Sortable: true},
		{Key: "gateway", Label: "Gateway", Sortable: true},
		{Key: "metric", Label: "Metric", Sortable: true},
		{Key: "protocol", Label: labelProtocol, Sortable: true},
		{Key: "device", Label: labelInterface, Sortable: true},
		{Key: segFamily, Label: labelFamily, Sortable: true},
	}

	var rows []WorkbenchTableRow
	for _, route := range routes {
		if filterProtocol != "" && route.Protocol != filterProtocol {
			continue
		}

		flags, flagClass := routeFlag(route)

		gw := route.NextHop
		if gw == "" {
			gw = "-"
		}
		dev := route.Device
		if dev == "" {
			dev = "-"
		}

		rows = append(rows, WorkbenchTableRow{
			Key:       route.Destination,
			Flags:     flags,
			FlagClass: flagClass,
			Cells: []string{
				route.Destination,
				gw,
				strconv.Itoa(route.Metric),
				route.Protocol,
				dev,
				route.Family,
			},
		})
	}

	return WorkbenchTableData{
		Title:        "Routes",
		Columns:      columns,
		Rows:         rows,
		EmptyMessage: "No routes found.",
		EmptyHint:    "Connected routes appear automatically when interfaces have addresses.",
	}
}

// The query values the routes page reads.
const (
	routeQueryInstance = "instance"
	routeQueryProtocol = "protocol"
	routeQueryPrefix   = "prefix"
)

// HandleRoutesPage renders the IP routes table content for the workbench. The
// table is that of one network instance, the default one until the user takes
// another. A read that fails is shown in the table: an empty one would say that
// the router has no route.
func HandleRoutesPage(renderer *Renderer, r *http.Request) template.HTML {
	query := r.URL.Query()
	named := readableInstances(r, networkinstance.GetRegistry().NamedRefs())

	var tableData WorkbenchTableData
	instance, readable := chosenInstance(query.Get(routeQueryInstance), named)
	if readable {
		routes, err := iface.ListKernelRoutes(instance, query.Get(routeQueryPrefix), routeDisplayLimit)
		tableData = buildRouteTableData(routes, query.Get(routeQueryProtocol))
		if err != nil {
			tableData.EmptyMessage, tableData.EmptyHint = routeReadFailure(err)
		}
	} else {
		// One text for a name no instance has and for one this user may not
		// read, so the page never says which names exist.
		tableData = buildRouteTableData(nil, "")
		tableData.EmptyMessage = "This page cannot show the routes of that network instance."
		tableData.EmptyHint = "No network instance has that name, or your account has no right to read it. Open this page from the menu to see the default instance."
	}
	tableData.Choice = instanceChoice(r, instance, named)
	return renderer.renderComponent("workbench_table", workbenchTable(tableData))
}

// routeReadFailure is what the page says of a failed read: the message is what failed,
// and the hint is why it matters and the command to run. An error that names its own
// cause and command keeps them.
func routeReadFailure(err error) (message, hint string) {
	why := "Ze cannot tell which routes the router has"
	fix := "ze doctor"
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		why, fix = refusal.Why(), refusal.Fix()
		if cause := refusal.Unwrap(); cause != nil {
			why += ": " + cause.Error()
		}
	}
	// The lines after the first are the why and the command of an operator error.
	problem, _, _ := strings.Cut(err.Error(), "\n")
	return "The routes could not be read: " + problem, why + ". To fix it: " + fix
}

// readableInstances keeps the named instances whose routes the user of r can read
// with `show network instance <name> route`. The names can be those of customers,
// so it keeps none for a user who cannot list them, and none when no authorizer
// can say yes. A router with no named instance asks the authorizer nothing, because each
// question can be a request to a TACACS+ server.
func readableInstances(r *http.Request, named []networkinstance.Ref) []networkinstance.Ref {
	if len(named) == 0 {
		return nil
	}
	authorizer := authorizerForRequest(r, nil)
	if authorizer == nil {
		return nil
	}
	username := GetUsernameFromRequest(r)
	if !authorizer.Authorize(username, r.RemoteAddr, "show network instance", true) {
		return nil
	}
	if !authorizer.Authorize(username, r.RemoteAddr, "show route", true) {
		return nil
	}
	bare := []string{command.VerbShow, "route"}
	return slices.DeleteFunc(named, func(instance networkinstance.Ref) bool {
		return aaa.DeniesFullLine(authorizer, username, bare, command.WithInstance(bare, instance.Name()), true)
	})
}

// chosenInstance answers the instance the page was asked for: the default one for
// no name, and false for a name that is not among those the user can read.
func chosenInstance(name string, readable []networkinstance.Ref) (networkinstance.Ref, bool) {
	if name == "" {
		return networkinstance.Ref{}, true
	}
	if name == networkinstance.DefaultName {
		return networkinstance.Ref{}, true
	}
	for _, instance := range readable {
		if instance.Name() == name {
			return instance, true
		}
	}
	return networkinstance.Ref{}, false
}

// instanceChoice is the select of the routes table. It is nil when the user has no
// instance to choose beside the default one.
func instanceChoice(r *http.Request, selected networkinstance.Ref, named []networkinstance.Ref) *WorkbenchTableChoice {
	if len(named) == 0 {
		return nil
	}
	choice := &WorkbenchTableChoice{
		Name:     routeQueryInstance,
		Label:    "Network instance",
		URL:      "/show/ip/routes/",
		Selected: selected.Name(),
		Options:  []WorkbenchTableChoiceOption{{Value: networkinstance.DefaultName, Label: networkinstance.DefaultName}},
	}
	for _, instance := range named {
		choice.Options = append(choice.Options, WorkbenchTableChoiceOption{Value: instance.Name(), Label: instance.Name()})
	}
	for _, key := range []string{routeQueryProtocol, routeQueryPrefix} {
		if value := r.URL.Query().Get(key); value != "" {
			choice.Keep = append(choice.Keep, WorkbenchTableChoiceOption{Value: value, Label: key})
		}
	}
	return choice
}
