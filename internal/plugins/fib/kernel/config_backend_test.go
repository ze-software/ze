//go:build !(linux && integration)

// Design: docs/architecture/fib/README.md -- test backend for the config this plugin reads
// Related: config_delivery_test.go -- the tests that load a whole config

package fibkernel

import (
	"errors"

	"github.com/ze-software/ze/internal/component/iface"
)

// init registers the interface backend a real ze build has. Reading a config
// refuses an interface backend the build does not register, and the schema
// default is kernel, so without it every config these tests read would be
// refused for that and not for its fib block. The integration build on Linux
// imports the real backend, which registers the same name.
func init() {
	err := iface.RegisterBackend("kernel", func() (iface.Backend, error) {
		return nil, errors.New("the kernel backend of this test build only names itself")
	})
	if err != nil {
		panic("BUG: register the test kernel backend: " + err.Error())
	}
}
