// Design: docs/architecture/storage/smart-health.md -- SMART disk health management
// Related: manager.go — storage manager lifecycle

package storage

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

var storageManagerPtr atomic.Pointer[Manager]

// SetStorageManager installs the storage manager for the show RPC.
func SetStorageManager(m *Manager) {
	storageManagerPtr.Store(m)
}

const cmdShowStorageSmart = "show storage smart"

func init() {
	command.RegisterShape([]string{cmdShowStorageSmart}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowStorageSmart}, command.ColumnOrder{
		"name", "transport", "healthy", "temp-celsius", "error-count",
		"percent-used", "available-spare", "power-on-hours", "smart-enabled",
		"unavailable", "last-checked", "last-short-test", "last-long-test",
	})
	command.RegisterAddressFields([]string{cmdShowStorageSmart})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-storage:show-smart",
			Handler:    handleShowStorageSmart,
		},
	)
}

func handleShowStorageSmart(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	m := storageManagerPtr.Load()
	if m == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "storage SMART management not configured",
		}, nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"devices": m.Status()},
	}, nil
}
