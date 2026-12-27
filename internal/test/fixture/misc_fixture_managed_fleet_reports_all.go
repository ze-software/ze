// Design: docs/architecture/fleet-config.md -- managed inventory and health reporting
// Related: misc_fixture_managed_fleet_reports.go -- fleetInventoryAnswer and queryInventory
// Related: misc_fixture_managed_fleet_registry.go -- registryRows and registryHubConfig
// Related: register_managed_fleet_reports.go -- registers the unnarrowed report check

package fixture

import (
	"context"
	"fmt"
	"reflect"
	"slices"
)

const fleetInventoryListCmd = "show fleet device inventory" + fleetJSONCompactSuffix

// queryInventoryList answers the rows of the inventory line that names no device.
func (s *fleetHoldScenario) queryInventoryList(ctx context.Context) ([]fleetInventoryAnswer, string, error) {
	raw, err := storageLiveRequest(ctx, s.hubOperator, fleetInventoryListCmd)
	if err != nil {
		return nil, raw, fmt.Errorf("%s: %w: %s", fleetInventoryListCmd, err, raw)
	}
	var rows []fleetInventoryAnswer
	if err := fleetDivergenceDecode(raw, &rows); err != nil {
		return nil, raw, fmt.Errorf("%s: %w: %s", fleetInventoryListCmd, err, raw)
	}
	return rows, raw, nil
}

// checkInventoryList requires the rows to be the devices of
// `show fleet devices`, in its order: the connected device with its report and
// the declared device that never connected, neither marked removed.
func (s *fleetHoldScenario) checkInventoryList(ctx context.Context, rows []fleetInventoryAnswer) error {
	devices, err := s.registryRows(ctx, fleetReportFixListDevices)
	if err != nil {
		return err
	}
	if len(devices) != 2 {
		return fmt.Errorf("the hub lists %d devices, want 2", len(devices))
	}
	if len(rows) != len(devices) {
		return fmt.Errorf("the inventory lists %d devices, want %d", len(rows), len(devices))
	}
	for i := range rows {
		if rows[i].Name != devices[i].Name {
			return fmt.Errorf("inventory row %d is %q, want %q as in %s", i, rows[i].Name, devices[i].Name, fleetReportFixListDevices)
		}
		if rows[i].Removed == nil {
			return fmt.Errorf("inventory row of %s carries no removed mark", rows[i].Name)
		}
		if *rows[i].Removed {
			return fmt.Errorf("declared device %s is marked removed", rows[i].Name)
		}
		want := fleetReportStatusNotReported
		if rows[i].Name == caTrustClientName {
			want = fleetReportStatusReported
		}
		if rows[i].Status != want {
			return fmt.Errorf("inventory status of %s is %q, want %q", rows[i].Name, rows[i].Status, want)
		}
		named, raw, err := s.queryInventory(ctx, rows[i].Name)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(named, rows[i]) {
			return fmt.Errorf("the row of %s differs between the list and the narrowed line: %s", rows[i].Name, raw)
		}
	}
	return nil
}

func managedFleetDeviceReportsAllDriver(ctx context.Context, args []string) error {
	return fleetHoldRunWithHubConfig(ctx, "managed/fleet-device-reports-all", args, false, registryHubConfig,
		func(ctx context.Context, s *fleetHoldScenario) error {
			err := s.withDevice(ctx, func(daemon *cachedBootDaemon) error {
				var last string
				var rows []fleetInventoryAnswer
				found := cachedBootWait(ctx, daemon, fleetHoldDoctorAttempts, func() bool {
					list, raw, queryErr := s.queryInventoryList(ctx)
					last = raw
					if queryErr != nil {
						last = queryErr.Error()
						return false
					}
					rows = list
					return slices.ContainsFunc(list, inventoryOnlineReady)
				})
				if !found {
					return fmt.Errorf("the inventory list never held the report of %s: %s", caTrustClientName, last)
				}
				return s.checkInventoryList(ctx, rows)
			})
			if err != nil {
				return err
			}
			return storageLiveOK("fleet inventory without a name listed every device with its own row")
		})
}
