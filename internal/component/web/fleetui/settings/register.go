// Design: docs/architecture/fleet-interface.md -- registers the hub SettingsPart when web and fleet UI are built without the sample

package settings

import (
	"github.com/ze-software/ze/internal/component/web/fleetui"
)

func init() {
	fleetui.MustRegisterSettingsPart(New())
}
