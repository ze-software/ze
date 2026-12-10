// Design: docs/architecture/fleet-config.md -- managed device registry on the hub
// Design: docs/architecture/api/commands.md -- show fleet devices and show fleet device
// Related: register.go -- RPC registration, response shapes and pipe filters

package managed

import (
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetDevicesPath = "show fleet devices"
	fleetDevicePath  = "show fleet device"
)

// fleetDeviceRow is the public table contract. Absent times and addresses are
// empty strings, so a never-connected row has the same columns as a live one.
type fleetDeviceRow struct {
	Name            string            `json:"name"`
	Connected       bool              `json:"connected"`
	ConfigState     string            `json:"config-state"`
	Labels          map[string]string `json:"labels"`
	HubVersion      string            `json:"hub-version"`
	DeviceVersion   string            `json:"device-version"`
	LastFetch       string            `json:"last-fetch"`
	LastFetchResult string            `json:"last-fetch-result"`
	ConnectedSince  string            `json:"connected-since"`
	LastSeen        string            `json:"last-seen"`
	SourceAddress   string            `json:"source-address"`
	EverConnected   bool              `json:"ever-connected"`
	Diverged        bool              `json:"diverged"`
	Removed         bool              `json:"removed"`
}

type fleetDeviceDetail struct {
	plugin.DataMarker
	fleetDeviceRow
	FirstConnected string `json:"first-connected"`
	LastAck        string `json:"last-ack"`
	AckVersion     string `json:"ack-version"`
	AckResult      string `json:"ack-result"`
	AckError       string `json:"ack-error"`
	LastFetchError string `json:"last-fetch-error"`
	Persisted      bool   `json:"persisted"`
	Unreadable     bool   `json:"unreadable"`
	RemovedAt      string `json:"removed-at"`
}

func deviceTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func deviceConfigState(device *pluginserver.ManagedDevice) string {
	switch {
	case device.Diverged:
		return colDiverged
	case device.LastFetch.IsZero():
		return "never-fetched"
	case device.AckResult == pluginserver.ManagedAckRefused:
		return "rejected"
	case device.AckResult == pluginserver.ManagedAckApplied && device.HubVersion != "" && device.AckVersion == device.HubVersion:
		return "in-sync"
	default:
		return "pending"
	}
}

func rowForDevice(device *pluginserver.ManagedDevice) fleetDeviceRow {
	labels := device.Labels
	if !device.Declared || labels == nil {
		labels = map[string]string{}
	}
	var addr string
	if device.SourceAddress.IsValid() {
		addr = device.SourceAddress.String()
	}
	return fleetDeviceRow{
		Name: device.Name, Connected: device.Connected, ConfigState: deviceConfigState(device),
		Labels: labels, HubVersion: device.HubVersion, DeviceVersion: device.DeviceVersion,
		LastFetch: deviceTime(device.LastFetch), LastFetchResult: device.LastFetchResult.String(),
		ConnectedSince: deviceTime(device.ConnectedSince), LastSeen: deviceTime(device.LastSeen),
		SourceAddress: addr, EverConnected: device.Connected || !device.FirstConnected.IsZero() ||
			!device.ConnectedSince.IsZero() || !device.LastSeen.IsZero(),
		Diverged: device.Diverged, Removed: !device.Declared,
	}
}

// splitFleetLabel accepts a nonempty key and value separated by the first '='.
// Cut leaves value empty when the separator is missing.
func splitFleetLabel(pair string) (key, value string, valid bool) {
	key, value, _ = strings.Cut(pair, "=")
	return key, value, key != "" && value != ""
}

// unknownFleetDeviceRefusal names the device command as the operator types it,
// `<path> | limit name <name>`, never a positional spelling no parser accepts.
func unknownFleetDeviceRefusal(path, name string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		fleetDeviceLimitFix(path, name)+": unknown device",
		"the hub has no declaration or record for this device",
		fleetDevicesPath,
	))
}

func handleFleetDevices(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	scope := pluginserver.ResolveFleetDeviceScope(ctx)
	devices, err := pluginserver.ManagedRegistrySnapshot()
	if err != nil {
		return registryReadRefusal(fleetDevicesPath, err), nil
	}
	rows := make(plugin.Slice[fleetDeviceRow], 0, len(devices))
	for i := range devices {
		if !scope.AllowsDevice(devices[i].Name) {
			continue
		}
		rows = append(rows, rowForDevice(&devices[i]))
	}
	// The only command-owned operation is `limit label <k=v>`. Successive
	// filters narrow the same sorted rows, so their order is preserved and an
	// empty answer is [].
	const limitLabelFix = "show fleet devices | limit label site=lon"
	for _, op := range validated.PipeOperations() {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return plugin.OperatorErrorResponse(opererr.New("unknown fleet device pipe operation "+op.Name,
				"the device list supports | limit label <key=value> selection", limitLabelFix)), nil
		}
		if len(op.Args) != 2 {
			return plugin.OperatorErrorResponse(opererr.New("show fleet devices limit accepts only label <key=value>",
				"each managed device label has a key and a value", limitLabelFix)), nil
		}
		if !strings.EqualFold(op.Args[0], pipeOpLabel) {
			return plugin.OperatorErrorResponse(opererr.New("show fleet devices limit accepts only label <key=value>",
				"each managed device label has a key and a value", limitLabelFix)), nil
		}
		key, value, valid := splitFleetLabel(op.Args[1])
		if !valid {
			return plugin.OperatorErrorResponse(opererr.New("the fleet label filter requires a key=value pair",
				"each managed device label has a key and a value", limitLabelFix)), nil
		}
		matched := rows[:0]
		for i := range rows {
			if actual, ok := rows[i].Labels[key]; ok && actual == value {
				matched = append(matched, rows[i])
			}
		}
		rows = matched
	}
	return plugin.NewResponse(plugin.StatusDone, rows), nil
}

func fleetDeviceLimitFix(path, example string) string {
	var tb textbuf.Buffer
	return tb.Str(path).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(fleetDeviceNameLeaf).Byte(' ').Str(example).String()
}

// requireFleetDeviceLimit extracts the single required device name from
// `| limit name <name>` and refuses positional arguments, unknown pipe
// operations, missing names, or conflicting device names.
func requireFleetDeviceLimit(path, purpose string, validated command.ValidatedArgs) (string, *plugin.Response) {
	if args := validated.Tokens(); len(args) > 0 {
		var what textbuf.Buffer
		what.Str(path).Str(": unexpected positional arguments")
		return "", plugin.OperatorErrorResponse(opererr.New(
			what.String(),
			path+" takes no positional arguments; narrow to one device with | limit name <name>",
			fleetDeviceLimitFix(path, "<name>"),
		))
	}
	ops := validated.PipeOperations()
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		return "", plugin.OperatorErrorResponse(opererr.New(
			"unknown pipe operation "+op.Name+" on "+path,
			path+" supports only | limit name <name>",
			fleetDeviceLimitFix(path, "<name>"),
		))
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, fleetDeviceNameLeaf)
	if len(names) == 0 {
		return "", plugin.OperatorErrorResponse(opererr.New(
			path+": a device name is required",
			purpose+"; run "+fleetDevicesPath+" to list managed devices",
			fleetDeviceLimitFix(path, "<name>"),
		))
	}
	selected := names[0]
	for _, candidate := range names[1:] {
		if candidate != selected {
			var what textbuf.Buffer
			what.Str(path).Str(": conflicting device names ").Str(selected).Str(" and ").Str(candidate)
			return "", plugin.OperatorErrorResponse(opererr.New(
				what.String(),
				purpose,
				fleetDeviceLimitFix(path, candidate),
			))
		}
	}
	return selected, nil
}

func handleFleetDevice(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, refusal := requireFleetDeviceLimit(
		fleetDevicePath,
		"the command reads the history of one managed device",
		validated,
	)
	if refusal != nil {
		return refusal, nil
	}
	if !pluginserver.ResolveFleetDeviceScope(ctx).AllowsDevice(name) {
		return unknownFleetDeviceRefusal(fleetDevicePath, name), nil
	}
	device, err := pluginserver.ManagedDeviceByName(name)
	if errors.Is(err, pluginserver.ErrManagedDeviceUnknown) {
		return unknownFleetDeviceRefusal(fleetDevicePath, name), nil
	}
	if err != nil {
		return registryReadRefusal(fleetDeviceLimitFix(fleetDevicePath, name), err), nil
	}
	detail := fleetDeviceDetail{
		fleetDeviceRow: rowForDevice(&device), FirstConnected: deviceTime(device.FirstConnected),
		LastAck: deviceTime(device.LastAck), AckResult: device.AckResult.String(),
		AckVersion: device.AckVersion, AckError: device.AckError, LastFetchError: device.LastFetchError,
		Persisted: device.Persisted, Unreadable: device.Unreadable, RemovedAt: deviceTime(device.RemovedAt),
	}
	return plugin.NewResponse(plugin.StatusDone, detail), nil
}

func registryReadRefusal(path string, cause error) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.Wrap(cause, path+": unable to read the device registry",
		"the hub could not supply its managed device records", "ze show doctor"))
}
