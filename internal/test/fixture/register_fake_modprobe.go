// Design: docs/functional-tests.md -- kernel module tests, a modprobe that records what Ze ran
// Related: fake_modprobe_fixture.go -- the setup step and the stand-in's body

package fixture

import "os"

// Ze executes the path /proc/sys/kernel/modprobe names. The setup step links
// this executable there under a name of its own, and a process started under
// that name is the stand-in, so it ends before any command line is read.
func init() {
	if mode, standIn := fakeModprobeMode(os.Args[0]); standIn {
		os.Exit(runFakeModprobe(mode, os.Args, os.Stderr))
	}
	Register("plugin/fake-modprobe", fakeModprobe)
}
