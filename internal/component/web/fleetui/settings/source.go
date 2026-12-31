// Design: docs/architecture/fleet-interface.md -- live hub SettingsPart reading running configuration
// Related: register.go -- registers Part at init
// Related: ../yang/ze-fleet-ui-conf.yang -- defines bus hub live-streams (0..64, default 64)

package settings

import (
	"context"
	"strconv"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

const doctorFix = "ze show doctor"

// Part is the live hub SettingsPart. It holds no state and reads the running
// configuration from each caller's Viewer.
type Part struct{}

// New answers a live hub SettingsPart.
func New() Part {
	return Part{}
}

type settingsViewer interface {
	AcceptedConfig() *zeconfig.Tree
}

// Settings answers the hub's fleet settings from the running configuration.
func (Part) Settings(ctx context.Context) (fleetui.Settings, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.Settings{}, err
	}

	return settingsFor(viewer)
}

func settingsFor(viewer settingsViewer) (fleetui.Settings, error) {
	tree := viewer.AcceptedConfig()
	if tree == nil {
		return fleetui.Settings{}, opererr.New(
			"The hub runs no configuration yet.",
			"Fleet settings come from the hub's running configuration, so none can be shown until one is loaded.",
			doctorFix)
	}

	bus := tree.GetContainer("bus")
	if bus == nil {
		return fleetui.Settings{}, nil
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return fleetui.Settings{}, nil
	}

	hubCfg, err := zeconfig.ExtractHubConfig(tree)
	if err != nil {
		return fleetui.Settings{}, opererr.Wrap(err,
			"The hub's fleet settings could not be read.",
			"Extracting the running hub configuration failed, so the settings page shows nothing rather than guessing defaults.",
			doctorFix)
	}

	return fleetui.Settings{
		OfflineAlarmDelay:   fleetui.Given(time.Duration(hubCfg.Alarms.OfflineDelaySeconds) * time.Second),
		CPUAlarmPercent:     fleetui.Given(float64(hubCfg.Alarms.ResourceCPUPercent)),
		MemoryAlarmPercent:  fleetui.Given(float64(hubCfg.Alarms.ResourceMemoryPercent)),
		StorageAlarmPercent: fleetui.Given(float64(hubCfg.Alarms.ResourceStoragePercent)),
		ResourceAlarmDelay:  fleetui.Given(time.Duration(hubCfg.Alarms.ResourceDurationSeconds) * time.Second),
		FinishedTasksKept:   fleetui.Given(hubCfg.Tasks.MaxFinished),
		EventStreamsMax:     fleetui.Given(LiveStreamsMax(tree)),
	}, nil
}

// LiveStreamsMax returns the configured bus hub live-streams limit from tree
// (0..fleetui.EventSubscriptionsMax, defaulting to fleetui.EventSubscriptionsMax).
func LiveStreamsMax(tree *zeconfig.Tree) int {
	if tree == nil {
		return fleetui.EventSubscriptionsMax
	}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return fleetui.EventSubscriptionsMax
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return fleetui.EventSubscriptionsMax
	}
	raw, ok := hub.Get("live-streams")
	if !ok {
		return fleetui.EventSubscriptionsMax
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fleetui.EventSubscriptionsMax
	}
	if n < 0 {
		return 0
	}
	if n > fleetui.EventSubscriptionsMax {
		return fleetui.EventSubscriptionsMax
	}
	return n
}
