// Design: docs/architecture/fleet-config.md -- managed device registry on the hub
// Design: docs/architecture/api/commands.md -- show fleet devices and show fleet device
// Related: register.go -- RPC registration, response shapes and pipe filters

package managed

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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
	RunningVersion  string            `json:"running-version"`
	LastFetch       string            `json:"last-fetch"`
	LastFetchResult string            `json:"last-fetch-result"`
	ConnectedSince  string            `json:"connected-since"`
	LastSeen        string            `json:"last-seen"`
	SourceAddress   string            `json:"source-address"`
	EverConnected   bool              `json:"ever-connected"`
	Diverged        bool              `json:"diverged"`
	Removed         bool              `json:"removed"`
	// Unreadable reports that the hub holds a history of the device and cannot
	// read it, so an empty time or version above is not a "never".
	Unreadable bool `json:"unreadable"`
	// RelayGrant and RelayProfile are what the device last stated that its hub
	// may run on it, and never empty (relayColumns).
	RelayGrant   string `json:"relay-grant"`
	RelayProfile string `json:"relay-profile"`
}

// relayNotKnown is both relay columns of a device that stated nothing: one that
// never connected, and one that cannot run a command for its hub.
const relayNotKnown = "not-known"

// relayProfileNone is the relay-profile of a device that lets its hub run
// nothing.
const relayProfileNone = "none"

// relayColumns answers the relay-grant and the relay-profile of a device.
func relayColumns(state managedhub.ManagedRelayState) (grant, profile string) {
	switch state.Grant {
	case managedhub.ManagedRelayGranted:
		return state.Grant.String(), state.Profile
	case managedhub.ManagedRelayNotGranted:
		return state.Grant.String(), relayProfileNone
	case managedhub.ManagedRelayUnknown, managedhub.ManagedRelayUnsupported:
	}
	return relayNotKnown, relayNotKnown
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
	RemovedAt      string `json:"removed-at"`
}

func deviceTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func deviceConfigState(device *managedhub.ManagedDevice) string {
	switch {
	case device.Diverged:
		return colDiverged
	case device.LastFetch.IsZero():
		return "never-fetched"
	case device.AckResult == managedhub.ManagedAckRefused:
		return "rejected"
	case device.AckResult == managedhub.ManagedAckApplied && device.HubVersion != "" && device.AckVersion == device.HubVersion:
		return "in-sync"
	default:
		return "pending"
	}
}

func rowForDevice(device *managedhub.ManagedDevice) fleetDeviceRow {
	labels := device.Labels
	if !device.Declared || labels == nil {
		labels = map[string]string{}
	}
	var addr string
	if device.SourceAddress.IsValid() {
		addr = device.SourceAddress.String()
	}
	relayGrant, relayProfile := relayColumns(device.Relay)
	return fleetDeviceRow{
		Name: device.Name, Connected: device.Connected, ConfigState: deviceConfigState(device),
		Labels: labels, HubVersion: device.HubVersion, DeviceVersion: device.DeviceVersion,
		RunningVersion: device.RunningVersion,
		LastFetch:      deviceTime(device.LastFetch), LastFetchResult: device.LastFetchResult.String(),
		ConnectedSince: deviceTime(device.ConnectedSince), LastSeen: deviceTime(device.LastSeen),
		SourceAddress: addr, EverConnected: device.Connected || !device.FirstConnected.IsZero() ||
			!device.ConnectedSince.IsZero() || !device.LastSeen.IsZero(),
		Diverged: device.Diverged, Removed: !device.Declared, Unreadable: device.Unreadable,
		RelayGrant: relayGrant, RelayProfile: relayProfile,
	}
}

// splitFleetLabel accepts a nonempty key and value separated by the first '='.
// Cut leaves value empty when the separator is missing.
func splitFleetLabel(pair string) (key, value string, valid bool) {
	key, value, _ = strings.Cut(pair, "=")
	return key, value, key != "" && value != ""
}

// heldNamesShownMax bounds the names a refusal lists, so a hub holding
// thousands of devices still answers one readable sentence.
const heldNamesShownMax = 16

// unknownDeviceRefusal refuses a device the hub holds no declaration or record
// for, or one the caller may not see: both answer the same, so the refusal
// tells nobody that a hidden device exists. It names the command as the
// operator types it, `<path> | limit <key> <name>`, and lists the devices the
// hub holds that the caller may see, bounded, so an unknown name never answers
// no rows.
func unknownDeviceRefusal(path, key, name string, scope managedhub.FleetDeviceScope) *plugin.Response {
	var problem, why textbuf.Buffer
	problem.Str(path).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(key).Byte(' ').Str(name).Str(": unknown device")
	why.Str("the hub has no declaration or record for this device; ").
		Str(listedNames("the devices it holds are ", "it holds no device you may see", visibleDeviceNames(scope)))
	return plugin.OperatorErrorResponse(opererr.New(problem.String(), why.String(), fleetDevicesPath))
}

// visibleDeviceNames answers the devices the running hub holds that scope
// lets the caller see, sorted.
func visibleDeviceNames(scope managedhub.FleetDeviceScope) []string {
	held := managedhub.ManagedDeviceNames()
	names := make([]string, 0, len(held))
	for _, name := range held {
		if scope.AllowsDevice(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// listedNames answers lead followed by names, at most heldNamesShownMax of
// them, or none when names is empty.
func listedNames(lead, none string, names []string) string {
	if len(names) == 0 {
		return none
	}
	shown := names[:min(len(names), heldNamesShownMax)]
	var tb textbuf.Buffer
	tb.Str(lead).Str(textbuf.Join(shown, ", "))
	if rest := len(names) - len(shown); rest > 0 {
		tb.Str(", and ").Int(int64(rest)).Str(" more")
	}
	return tb.String()
}

// unheldDeviceRefusal judges the devices a line named with `| limit device`,
// for a query that answered nothing: the first one the caller may not see, or
// that the hub's registry does not hold, is refused as unknown, and refused is
// true. refused is false when every named device is held, so an empty answer
// then means nothing matched; err is a registry read failure other than an
// unknown device.
func unheldDeviceRefusal(path string, devices []string, scope managedhub.FleetDeviceScope) (refusal *plugin.Response, refused bool, err error) {
	for _, name := range devices {
		if !scope.AllowsDevice(name) {
			return unknownDeviceRefusal(path, pipeOpDevice, name, scope), true, nil
		}
		_, lookupErr := managedhub.ManagedDeviceByName(name)
		if errors.Is(lookupErr, managedhub.ErrManagedDeviceUnknown) {
			return unknownDeviceRefusal(path, pipeOpDevice, name, scope), true, nil
		}
		if lookupErr != nil {
			return nil, false, lookupErr
		}
	}
	return nil, false, nil
}

// readableFleetDevices answers every device the running hub declares or
// remembers that scope lets the caller read, sorted by name. The error is a
// registry read failure, never an empty answer.
func readableFleetDevices(scope managedhub.FleetDeviceScope) ([]managedhub.ManagedDevice, error) {
	devices, err := managedhub.ManagedRegistrySnapshot()
	if err != nil {
		return nil, err
	}
	readable := devices[:0]
	for i := range devices {
		if scope.AllowsDevice(devices[i].Name) {
			readable = append(readable, devices[i])
		}
	}
	return readable, nil
}

func handleFleetDevices(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	scope := managedhub.ResolveFleetDeviceScope(ctx)
	devices, err := readableFleetDevices(scope)
	if err != nil {
		return registryReadRefusal(fleetDevicesPath, scope, err), nil
	}
	rows := make(plugin.Slice[fleetDeviceRow], 0, len(devices))
	for i := range devices {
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
			return plugin.OperatorErrorResponse(unjudgedValueError(fleetDevicesPath, pipeOpLabel, op.Args[1])), nil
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

// requireFleetDeviceLimit answers the one device name of `| limit name <name>`
// for a command that reads a single device, and refuses a line without one.
func requireFleetDeviceLimit(path, purpose string, validated command.ValidatedArgs) (string, *plugin.Response) {
	name, named, refusal := fleetDeviceLimit(path, purpose, validated)
	if refusal != nil {
		return "", refusal
	}
	if !named {
		return "", deviceNameRequiredRefusal(path, purpose)
	}
	return name, nil
}

func deviceNameRequiredRefusal(path, purpose string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		path+": a device name is required",
		purpose+"; run "+fleetDevicesPath+" to list managed devices",
		fleetDeviceLimitFix(path, "<name>"),
	))
}

// fleetDeviceLimit reads the device a line names with `| limit name <name>`.
// named is false only for a line with no command-owned pipe operation, which
// selects no single device. It refuses an unknown pipe operation, a limit that
// names no device, and conflicting device names. A word typed after the
// command never reaches it: the dispatcher rewrites one word into
// `| limit name <word>` (the command's default selector) and refuses more.
func fleetDeviceLimit(path, purpose string, validated command.ValidatedArgs) (name string, named bool, refusal *plugin.Response) {
	ops := validated.PipeOperations()
	if len(ops) == 0 {
		return "", false, nil
	}
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		return "", false, plugin.OperatorErrorResponse(opererr.New(
			"unknown pipe operation "+op.Name+" on "+path,
			path+" supports only | limit name <name>",
			fleetDeviceLimitFix(path, "<name>"),
		))
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, fleetDeviceNameLeaf)
	if len(names) == 0 {
		return "", false, deviceNameRequiredRefusal(path, purpose)
	}
	selected := names[0]
	for _, candidate := range names[1:] {
		if candidate != selected {
			var what textbuf.Buffer
			what.Str(path).Str(": conflicting device names ").Str(selected).Str(" and ").Str(candidate)
			return "", false, plugin.OperatorErrorResponse(opererr.New(
				what.String(),
				purpose,
				fleetDeviceLimitFix(path, candidate),
			))
		}
	}
	return selected, true, nil
}

func handleFleetDevice(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, refusal := requireFleetDeviceLimit(
		fleetDevicePath,
		"the command reads the history of one managed device",
		validated,
	)
	if refusal != nil {
		return refusal, nil
	}
	device, refusal := managedDeviceInScope(fleetDevicePath, name, managedhub.ResolveFleetDeviceScope(ctx))
	if refusal != nil {
		return refusal, nil
	}
	detail := fleetDeviceDetail{
		fleetDeviceRow: rowForDevice(&device), FirstConnected: deviceTime(device.FirstConnected),
		LastAck: deviceTime(device.LastAck), AckResult: device.AckResult.String(),
		AckVersion: device.AckVersion, AckError: device.AckError, LastFetchError: device.LastFetchError,
		Persisted: device.Persisted, RemovedAt: deviceTime(device.RemovedAt),
	}
	return plugin.NewResponse(plugin.StatusDone, detail), nil
}

// registryReadRefusal answers that the registry cannot be read. When the cause
// is the configuration of a device scope hides, the answer leaves the cause
// out, because it names that device. The hub reports it to ze show doctor.
func registryReadRefusal(path string, scope managedhub.FleetDeviceScope, cause error) *plugin.Response {
	what := path + ": unable to read the device registry"
	const (
		why = "the hub could not supply its managed device records"
		fix = "ze show doctor"
	)
	if failed, ok := errors.AsType[*managedhub.DeviceConfigReadError](cause); ok && !scope.AllowsDevice(failed.Device) {
		return plugin.OperatorErrorResponse(opererr.New(what, why, fix))
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(cause, what, why, fix))
}
