// Design: docs/architecture/fleet-config.md -- managed inventory and health reporting
// Related: misc_fixture_managed_fleet_reports.go -- fleetInventoryAnswer, queryInventory, fleetHealthAnswer and queryHealth
// Related: misc_fixture_managed_fleet_registry.go -- registryRows and registryHubConfig
// Related: register_managed_fleet_reports.go -- registers the unnarrowed report check

package fixture

import (
	"context"
	"fmt"
	"reflect"
	"slices"
)

const (
	fleetInventoryListCmd = "show fleet device inventory" + fleetJSONCompactSuffix
	fleetHealthListCmd    = "show fleet device health" + fleetJSONCompactSuffix
)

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

// queryHealthList answers the rows of the health line that names no device.
func (s *fleetHoldScenario) queryHealthList(ctx context.Context) ([]fleetHealthAnswer, string, error) {
	raw, err := storageLiveRequest(ctx, s.hubOperator, fleetHealthListCmd)
	if err != nil {
		return nil, raw, fmt.Errorf("%s: %w: %s", fleetHealthListCmd, err, raw)
	}
	var rows []fleetHealthAnswer
	if err := fleetDivergenceDecode(raw, &rows); err != nil {
		return nil, raw, fmt.Errorf("%s: %w: %s", fleetHealthListCmd, err, raw)
	}
	return rows, raw, nil
}

// reportedDevices answers the two names `show fleet devices` lists, in its
// order, and refuses a list of another length than rows.
func (s *fleetHoldScenario) reportedDevices(ctx context.Context, report string, rows int) ([]string, error) {
	devices, err := s.registryRows(ctx, fleetReportFixListDevices)
	if err != nil {
		return nil, err
	}
	if len(devices) != 2 {
		return nil, fmt.Errorf("the hub lists %d devices, want 2", len(devices))
	}
	if rows != len(devices) {
		return nil, fmt.Errorf("the %s lists %d devices, want %d", report, rows, len(devices))
	}
	names := make([]string, 0, len(devices))
	for i := range devices {
		names = append(names, devices[i].Name)
	}
	return names, nil
}

// checkDeclaredRow requires a report row to be of the device want and to carry
// a removed mark that is false.
func checkDeclaredRow(report, name, want string, removed *bool) error {
	if name != want {
		return fmt.Errorf("%s row is %q, want %q as in %s", report, name, want, fleetReportFixListDevices)
	}
	if removed == nil {
		return fmt.Errorf("%s row of %s carries no removed mark", report, name)
	}
	if *removed {
		return fmt.Errorf("the %s marks declared device %s removed", report, name)
	}
	return nil
}

// checkHealthList requires the rows to be the devices of `show fleet devices`,
// in its order: the connected device with its reported health and the declared
// device that never connected with an empty component list, neither marked
// removed.
func (s *fleetHoldScenario) checkHealthList(ctx context.Context, rows []fleetHealthAnswer) error {
	names, err := s.reportedDevices(ctx, "health", len(rows))
	if err != nil {
		return err
	}
	for i := range rows {
		if err := checkDeclaredRow("health", rows[i].Name, names[i], rows[i].Removed); err != nil {
			return err
		}
		if rows[i].Components == nil {
			return fmt.Errorf("the health row of %s holds no component list", rows[i].Name)
		}
		if rows[i].Name == caTrustClientName {
			if !isKnownFleetHealthStatus(rows[i].Status) {
				return fmt.Errorf("health status of %s is %q, want healthy, degraded or down", rows[i].Name, rows[i].Status)
			}
		} else if rows[i].Status != fleetReportStatusNotReported {
			return fmt.Errorf("health status of %s is %q, want %q", rows[i].Name, rows[i].Status, fleetReportStatusNotReported)
		}
		named, raw, err := s.queryHealth(ctx, rows[i].Name)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(named, rows[i]) {
			return fmt.Errorf("the health row of %s differs between the list and the narrowed line: %s", rows[i].Name, raw)
		}
	}
	return nil
}

// checkInventoryList requires the rows to be the devices of
// `show fleet devices`, in its order: the connected device with its report and
// the declared device that never connected, neither marked removed.
func (s *fleetHoldScenario) checkInventoryList(ctx context.Context, rows []fleetInventoryAnswer) error {
	names, err := s.reportedDevices(ctx, "inventory", len(rows))
	if err != nil {
		return err
	}
	for i := range rows {
		if err := checkDeclaredRow("inventory", rows[i].Name, names[i], rows[i].Removed); err != nil {
			return err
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
				if err := s.checkInventoryList(ctx, rows); err != nil {
					return err
				}
				var health []fleetHealthAnswer
				found = cachedBootWait(ctx, daemon, fleetHoldDoctorAttempts, func() bool {
					list, raw, queryErr := s.queryHealthList(ctx)
					last = raw
					if queryErr != nil {
						last = queryErr.Error()
						return false
					}
					health = list
					return slices.ContainsFunc(list, healthOnlineReady)
				})
				if !found {
					return fmt.Errorf("the health list never held the report of %s: %s", caTrustClientName, last)
				}
				return s.checkHealthList(ctx, health)
			})
			if err != nil {
				return err
			}
			return storageLiveOK("fleet inventory without a name listed every device with its own row, and so did fleet device health")
		})
}
