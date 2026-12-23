//go:build !linux

// Related: doctor_test.go -- the stand-in for the kernel interface backend
// Related: mitigation_drop_integration_linux_test.go -- links the real firewall backend on Linux

package local

import (
	"errors"

	"github.com/ze-software/ze/internal/component/firewall"
)

// init registers a stand-in for the kernel firewall backend, which every accepted
// configuration selects by default. No test loads it.
func init() {
	if err := firewall.RegisterBackend("kernel", func() (firewall.Backend, error) {
		return nil, errors.New("this test binary has no firewall backend")
	}); err != nil {
		panic("BUG: test firewall backend registration refused: " + err.Error())
	}
}
