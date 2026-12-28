// Design: docs/architecture/fleet-config.md -- managed device inventory and health reporting
// Design: docs/architecture/api/commands.md -- show fleet device inventory, health, and estate summary
// Related: register.go -- RPC registration, response shapes, and pipe filters
// Related: cmd_devices.go -- shared deviceTime, registryReadRefusal, readableFleetDevices, and device limit helpers

package managed

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	fleetDeviceInventoryPath     = "show fleet device inventory"
	fleetDeviceHealthPath        = "show fleet device health"
	fleetHealthPath              = "show fleet health"
	fleetDeviceNameLeaf          = "name"
	fleetReportStatusReported    = "reported"
	fleetReportStatusNotReported = "not-reported"
)

// fleetDeviceInventoryRow is one device in the list answered by
// `show fleet device inventory`, with or without `| limit name <name>`.
type fleetDeviceInventoryRow struct {
	Name            string                  `json:"name"`
	Connected       bool                    `json:"connected"`
	Reported        bool                    `json:"reported"`
	Status          string                  `json:"status"`
	ReceivedAt      string                  `json:"received-at"`
	CollectedAt     string                  `json:"collected-at,omitempty"`
	SoftwareVersion string                  `json:"software-version,omitempty"`
	Model           string                  `json:"model,omitempty"`
	Serial          string                  `json:"serial,omitempty"`
	CPU             *fleet.InventoryCPU     `json:"cpu,omitempty"`
	NIC             *fleet.InventoryNIC     `json:"nic,omitempty"`
	Memory          *fleet.InventoryMemory  `json:"memory,omitempty"`
	Storage         *fleet.InventoryStorage `json:"storage,omitempty"`
	DMI             *fleet.InventoryDMI     `json:"dmi,omitempty"`
	Removed         bool                    `json:"removed"`
}

// fleetDeviceHealthRow is one device in the list answered by
// `show fleet device health`, with or without `| limit name <name>`.
type fleetDeviceHealthRow struct {
	Name       string                  `json:"name"`
	Connected  bool                    `json:"connected"`
	Reported   bool                    `json:"reported"`
	Status     string                  `json:"status"`
	ReceivedAt string                  `json:"received-at"`
	CheckedAt  string                  `json:"checked-at,omitempty"`
	Components []fleet.HealthComponent `json:"components"`
	Removed    bool                    `json:"removed"`
}

// fleetHealthDeviceRow describes one degraded or down declared device inside
// fleetHealthSummaryDoc.
type fleetHealthDeviceRow struct {
	Name       string                  `json:"name"`
	Status     string                  `json:"status"`
	Connected  bool                    `json:"connected"`
	ReceivedAt string                  `json:"received-at"`
	CheckedAt  string                  `json:"checked-at,omitempty"`
	Components []fleet.HealthComponent `json:"components"`
}

// fleetHealthSummaryDoc is the structured document answered by
// `show fleet health`.
type fleetHealthSummaryDoc struct {
	plugin.DataMarker
	Total      int                    `json:"total"`
	Healthy    int                    `json:"healthy"`
	Degraded   int                    `json:"degraded"`
	Down       int                    `json:"down"`
	Unreported int                    `json:"unreported"`
	Devices    []fleetHealthDeviceRow `json:"devices"`
}

// selectFleetDevices answers the devices a report line selects: the one that
// `| limit name <name>` names, or, without it, every device the caller may
// read, in the order of `show fleet devices`. A device the hub only remembers
// is among them, with Declared false. The caller owns the answered devices.
func selectFleetDevices(
	ctx *plugindispatch.CommandContext,
	path, purpose string,
	validated command.ValidatedArgs,
) ([]managedhub.ManagedDevice, *plugin.Response) {
	name, named, refusal := fleetDeviceLimit(path, purpose, validated)
	if refusal != nil {
		return nil, refusal
	}
	scope := managedhub.ResolveFleetDeviceScope(ctx)
	if named {
		device, deviceRefusal := managedDeviceInScope(path, name, scope)
		if deviceRefusal != nil {
			return nil, deviceRefusal
		}
		return []managedhub.ManagedDevice{device}, nil
	}
	devices, err := readableFleetDevices(scope)
	if err != nil {
		return nil, registryReadRefusal(path, scope, err)
	}
	return devices, nil
}

// managedDeviceInScope answers the named device, or the refusal of path when
// the hub does not hold it, the caller may not read it, or the registry cannot
// be read. The first two are refused in the same words.
func managedDeviceInScope(
	path, name string,
	scope managedhub.FleetDeviceScope,
) (managedhub.ManagedDevice, *plugin.Response) {
	if !scope.AllowsDevice(name) {
		return managedhub.ManagedDevice{}, unknownDeviceRefusal(path, fleetDeviceNameLeaf, name, scope)
	}
	device, err := managedhub.ManagedDeviceByName(name)
	if errors.Is(err, managedhub.ErrManagedDeviceUnknown) {
		return managedhub.ManagedDevice{}, unknownDeviceRefusal(path, fleetDeviceNameLeaf, name, scope)
	}
	if err != nil {
		return managedhub.ManagedDevice{}, registryReadRefusal(fleetDeviceLimitFix(path, name), scope, err)
	}
	return device, nil
}

func handleFleetDeviceInventory(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	devices, refusal := selectFleetDevices(
		ctx,
		fleetDeviceInventoryPath,
		"| limit name <name> selects the reported inventory of one managed device",
		validated,
	)
	if refusal != nil {
		return refusal, nil
	}
	rows := make(plugin.Slice[fleetDeviceInventoryRow], 0, len(devices))
	for i := range devices {
		rows = append(rows, inventoryRowFromDevice(&devices[i]))
	}
	return plugin.NewResponse(plugin.StatusDone, rows), nil
}

// inventoryRowFromDevice points the row at the report inside device, a
// snapshot the caller owns, which MUST NOT change while the row is in use.
func inventoryRowFromDevice(device *managedhub.ManagedDevice) fleetDeviceInventoryRow {
	row := fleetDeviceInventoryRow{
		Name:      device.Name,
		Connected: device.Connected,
		Status:    fleetReportStatusNotReported,
		Removed:   !device.Declared,
	}
	if device.Inventory == nil {
		return row
	}
	report := &device.Inventory.Report
	row.Reported = true
	row.Status = fleetReportStatusReported
	row.ReceivedAt = deviceTime(device.Inventory.ReceivedAt)
	row.CollectedAt = report.CollectedAt
	row.SoftwareVersion = report.SoftwareVersion
	if report.DMI.Available {
		row.Model = report.DMI.Model
		row.Serial = report.DMI.Serial
	}
	row.CPU = &report.CPU
	row.NIC = &report.NIC
	row.Memory = &report.Memory
	row.Storage = &report.Storage
	row.DMI = &report.DMI
	return row
}

func handleFleetDeviceHealth(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	devices, refusal := selectFleetDevices(
		ctx,
		fleetDeviceHealthPath,
		"| limit name <name> selects the reported component health of one managed device",
		validated,
	)
	if refusal != nil {
		return refusal, nil
	}
	rows := make(plugin.Slice[fleetDeviceHealthRow], 0, len(devices))
	for i := range devices {
		rows = append(rows, healthRowFromDevice(&devices[i]))
	}
	return plugin.NewResponse(plugin.StatusDone, rows), nil
}

// healthRowFromDevice answers the row of device, with an empty component list,
// never null, when no component was reported. The row shares the components of
// device, a snapshot the caller owns, which MUST NOT change while the row is in
// use.
func healthRowFromDevice(device *managedhub.ManagedDevice) fleetDeviceHealthRow {
	row := fleetDeviceHealthRow{
		Name:       device.Name,
		Connected:  device.Connected,
		Status:     fleetReportStatusNotReported,
		Components: []fleet.HealthComponent{},
		Removed:    !device.Declared,
	}
	if device.Health == nil {
		return row
	}
	report := &device.Health.Report
	row.Reported = true
	row.Status = report.Status.String()
	row.ReceivedAt = deviceTime(device.Health.ReceivedAt)
	row.CheckedAt = report.CheckedAt
	if report.Components != nil {
		row.Components = report.Components
	}
	return row
}

func fleetHealthRowFromDevice(device *managedhub.ManagedDevice) fleetHealthDeviceRow {
	report := device.Health.Report.Clone()
	components := report.Components
	if components == nil {
		components = []fleet.HealthComponent{}
	}
	return fleetHealthDeviceRow{
		Name:       device.Name,
		Status:     report.Status.String(),
		Connected:  device.Connected,
		ReceivedAt: deviceTime(device.Health.ReceivedAt),
		CheckedAt:  report.CheckedAt,
		Components: components,
	}
}

func handleFleetHealth(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	scope := managedhub.ResolveFleetDeviceScope(ctx)
	devices, err := managedhub.ManagedRegistrySnapshot()
	if err != nil {
		return registryReadRefusal(fleetHealthPath, scope, err), nil
	}
	doc := fleetHealthSummaryDoc{
		Devices: []fleetHealthDeviceRow{},
	}
	for i := range devices {
		device := &devices[i]
		if !device.Declared {
			continue
		}
		if !scope.AllowsDevice(device.Name) {
			continue
		}
		doc.Total++
		if device.Health == nil {
			doc.Unreported++
			continue
		}
		switch device.Health.Report.Status {
		case fleet.HealthStatusHealthy:
			doc.Healthy++
		case fleet.HealthStatusDegraded:
			doc.Degraded++
			doc.Devices = append(doc.Devices, fleetHealthRowFromDevice(device))
		case fleet.HealthStatusDown:
			doc.Down++
			doc.Devices = append(doc.Devices, fleetHealthRowFromDevice(device))
		case fleet.HealthStatusUnspecified:
			doc.Unreported++
		default:
			// Open enum from pkg/fleet: treat an unrecognized status as unreported.
			doc.Unreported++
		}
	}
	return plugin.NewResponse(plugin.StatusDone, doc), nil
}
