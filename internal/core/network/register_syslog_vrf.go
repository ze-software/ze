// Design: docs/architecture/config/environment.md -- VRF syslog socket binding and device index hook
// Related: source_vrf.go -- VRF-bound UDP socket helpers
// Related: ../slogutil/syslog.go -- RegisterSyslogVRFSupport

package network

import (
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func init() {
	slogutil.RegisterSyslogVRFSupport(vrfnet.DialUDP, vrfnet.DeviceIndex, networkinstance.MissingDeviceFix())
}
