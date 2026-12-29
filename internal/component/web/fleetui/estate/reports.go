// Design: docs/architecture/fleet-interface.md -- the inventory and the health each device reported
// Overview: facts.go -- asks a command for every device or for one, and reads its rows
// Related: register.go -- registers the part
//
// The rows are the public JSON contract of show fleet device inventory and show
// fleet device health. This file shares no type with either command.

package estate

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two commands the part runs.
const (
	inventoryCommand = "show fleet device inventory"
	healthCommand    = "show fleet device health"
	reportFilter     = " | limit name "
)

// The kinds of hardware an inventory names (fleetui.HardwareItem).
const (
	hardwareProcessor = "processor"
	hardwareMemory    = "memory"
	hardwareNetwork   = "network interface"
	hardwareStorage   = "storage"
)

var (
	inventories = factQuestion[inventoryRow, inventoryFacts]{
		command: inventoryCommand, filter: reportFilter, read: (*inventoryRow).fact,
	}
	healthReports = factQuestion[healthRow, healthFacts]{
		command: healthCommand, filter: reportFilter, read: (*healthRow).fact,
	}
)

// reportsPart is the inventory-health part of a hub
// (fleetui.InventoryHealthPart). It answers what each device last reported,
// after the device disconnected too, because the hub keeps it. Safe for
// concurrent use.
type reportsPart struct{}

// InventoryHealth answers the reports of every declared device the viewer may
// see, by name. A device that reported neither is absent.
func (reportsPart) InventoryHealth(ctx context.Context) (map[string]fleetui.InventoryHealth, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return allReports(ctx, viewer)
}

// InventoryHealthOf answers the reports of one device. The zero value is a
// device that reported nothing.
func (reportsPart) InventoryHealthOf(ctx context.Context, name string) (fleetui.InventoryHealth, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.InventoryHealth{}, err
	}

	return reportsOf(ctx, viewer, name)
}

// allReports joins the two commands by device name, as the account of runner.
// When either fails there is no answer: a half would say that no device has
// reported the other half.
func allReports(ctx context.Context, runner commandRunner) (map[string]fleetui.InventoryHealth, error) {
	inventory, err := inventories.all(ctx, runner)
	if err != nil {
		return nil, err
	}
	health, err := healthReports.all(ctx, runner)
	if err != nil {
		return nil, err
	}

	reports := make(map[string]fleetui.InventoryHealth, max(len(inventory), len(health)))
	for name := range inventory {
		reports[name] = joinReports(inventory[name], health[name])
	}
	for name := range health {
		if _, joined := reports[name]; !joined {
			reports[name] = joinReports(nil, health[name])
		}
	}

	return reports, nil
}

// reportsOf answers what allReports holds for one device.
func reportsOf(ctx context.Context, runner commandRunner, name string) (fleetui.InventoryHealth, error) {
	inventory, unknown, err := inventories.ofChecked(ctx, runner, name)
	if err != nil {
		return fleetui.InventoryHealth{}, err
	}
	if unknown {
		return fleetui.InventoryHealth{}, nil
	}
	health, err := healthReports.of(ctx, runner, name)
	if err != nil {
		return fleetui.InventoryHealth{}, err
	}

	return joinReports(inventory, health), nil
}

// inventoryFacts is what one device reported about itself, or nil when it
// reported nothing.
type inventoryFacts *fleetui.InventoryHealth

// healthFacts holds the components of one health report. It is nil for a device
// that sent none, and empty for a report with no component.
type healthFacts []fleetui.HealthComponent

// joinReports answers one device's two reports as the part gives them.
func joinReports(inventory inventoryFacts, health healthFacts) fleetui.InventoryHealth {
	var joined fleetui.InventoryHealth
	if inventory != nil {
		joined = *inventory
	}
	// A report that names no component is a report too: health is then empty, and
	// never nil.
	joined.HealthReported = health != nil
	joined.Health = health

	return joined
}

// inventoryRow is what this package reads of one row of the inventory command. A
// key the command adds is ignored.
type inventoryRow struct {
	Name     field[string] `json:"name"`
	Reported field[bool]   `json:"reported"`
	Removed  field[bool]   `json:"removed"`

	SoftwareVersion string `json:"software-version"`
	Model           string `json:"model"`
	Serial          string `json:"serial"`

	CPU struct {
		Available   bool   `json:"available"`
		LogicalCPUs int64  `json:"logical-cpus"`
		Model       string `json:"model"`
	} `json:"cpu"`
	NIC struct {
		Available bool     `json:"available"`
		Count     int64    `json:"count"`
		Drivers   []string `json:"drivers"`
	} `json:"nic"`
	Memory struct {
		Available  bool   `json:"available"`
		TotalBytes uint64 `json:"total-bytes"`
		ECC        *struct {
			Correctable   uint64 `json:"correctable-errors"`
			Uncorrectable uint64 `json:"uncorrectable-errors"`
		} `json:"ecc"`
	} `json:"memory"`
	Storage struct {
		Available   bool   `json:"available"`
		DeviceCount int64  `json:"device-count"`
		TotalBytes  uint64 `json:"total-bytes"`
	} `json:"storage"`
}

// fact answers the inventory the row holds. The commands carry no kernel, no
// build and no management address, so those stay not reported.
func (row *inventoryRow) fact() (deviceFact[inventoryFacts], error) {
	if err := requireKeys(row.Name, rowKey{"reported", row.Reported.held}, rowKey{rowKeyRemoved, row.Removed.held}); err != nil {
		return deviceFact[inventoryFacts]{}, err
	}
	fact := deviceFact[inventoryFacts]{name: row.Name.value}
	if row.Removed.value {
		return fact, nil
	}
	if !row.Reported.value {
		return fact, nil
	}

	fact.held = true
	fact.value = &fleetui.InventoryHealth{
		Inventory: fleetui.Inventory{
			Reported: true, Model: reportedText(row.Model), Serial: reportedText(row.Serial),
			SoftwareVersion: reportedText(row.SoftwareVersion),
		},
		Hardware: row.hardware(),
	}

	return fact, nil
}

// reportedText answers a text the device reported. The command leaves out one
// the device did not, which is then not reported.
func reportedText(text string) fleetui.Fact[string] {
	if text == "" {
		return fleetui.Fact[string]{}
	}

	return fleetui.Given(text)
}

// hardware answers one item for each kind of hardware the device could read. A
// kind it could not read is left out.
func (row *inventoryRow) hardware() []fleetui.HardwareItem {
	items := []fleetui.HardwareItem{}
	if row.CPU.Available {
		item := fleetui.HardwareItem{Kind: hardwareProcessor, Description: counted(row.CPU.LogicalCPUs, "logical processor")}
		if row.CPU.Model != "" {
			item.Description, item.Detail = row.CPU.Model, item.Description
		}
		items = append(items, item)
	}
	if row.Memory.Available {
		item := fleetui.HardwareItem{Kind: hardwareMemory, Description: fleetui.SizeText(row.Memory.TotalBytes)}
		if ecc := row.Memory.ECC; ecc != nil {
			item.Detail = textbuf.New().Str("ECC: ").Uint(ecc.Correctable).Str(" corrected, ").
				Uint(ecc.Uncorrectable).Str(" uncorrected errors").Slice()
		}
		items = append(items, item)
	}
	if row.NIC.Available {
		item := fleetui.HardwareItem{Kind: hardwareNetwork, Description: counted(row.NIC.Count, "physical interface")}
		if len(row.NIC.Drivers) > 0 {
			item.Detail = textbuf.New().Str("drivers: ").Join(row.NIC.Drivers, ", ").Slice()
		}
		items = append(items, item)
	}
	if row.Storage.Available {
		items = append(items, fleetui.HardwareItem{
			Kind: hardwareStorage, Description: counted(row.Storage.DeviceCount, "drive"),
			Detail: fleetui.SizeText(row.Storage.TotalBytes) + " in total",
		})
	}

	return items
}

// counted writes a count with its unit: "1 drive", "4 drives".
func counted(count int64, unit string) string {
	text := textbuf.New().Int(count).Byte(' ').Str(unit)
	if count != 1 {
		text.Byte('s')
	}

	return text.Slice()
}

// healthRow is what this package reads of one row of the health command.
type healthRow struct {
	Name       field[string]            `json:"name"`
	Reported   field[bool]              `json:"reported"`
	Removed    field[bool]              `json:"removed"`
	Components field[[]healthComponent] `json:"components"`
}

// healthComponent is one component of a health row.
type healthComponent struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// fact answers the components the row holds, all of them and in its order.
func (row *healthRow) fact() (deviceFact[healthFacts], error) {
	if err := requireKeys(row.Name, rowKey{"reported", row.Reported.held}, rowKey{rowKeyRemoved, row.Removed.held},
		rowKey{"components", row.Components.held}); err != nil {
		return deviceFact[healthFacts]{}, err
	}
	name := row.Name.value
	if row.Removed.value {
		return deviceFact[healthFacts]{name: name}, nil
	}
	if !row.Reported.value {
		return deviceFact[healthFacts]{name: name}, nil
	}
	if count := len(row.Components.value); count > fleetui.HealthComponentsMax {
		return deviceFact[healthFacts]{}, fmt.Errorf("the device %q reported %d components, and a page shows at most %d",
			name, count, fleetui.HealthComponentsMax)
	}

	components := make(healthFacts, 0, len(row.Components.value))
	for _, reported := range row.Components.value {
		state, known := healthStates[reported.Status]
		if !known {
			return deviceFact[healthFacts]{}, fmt.Errorf("the component %q of the device %q has the status %q, which this release does not know",
				reported.Name, name, reported.Status)
		}
		components = append(components, fleetui.HealthComponent{Name: reported.Name, State: state, Detail: reported.Reason})
	}

	return deviceFact[healthFacts]{name: name, held: true, value: components}, nil
}

// healthStates reads the status of a component, in the words of the command.
var healthStates = map[string]fleetui.HealthState{
	"healthy":  fleetui.HealthStateHealthy,
	"degraded": fleetui.HealthStateDegraded,
	"down":     fleetui.HealthStateDown,
}
