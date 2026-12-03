// Design: docs/architecture/api/process-protocol.md -- daemon-only configuration in plugin callbacks.

package pki

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterDaemonConfigSubtree("pki/local-ca"); err != nil {
		panic("BUG: pki: local CA config projection registration failed: " + err.Error())
	}
}
