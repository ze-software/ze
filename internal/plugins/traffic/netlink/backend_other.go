// Design: docs/architecture/traffic/README.md -- kernel traffic control backend stub for non-Linux

//go:build !linux

package trafficnetlink

import (
	"fmt"
	"runtime"

	"github.com/ze-software/ze/internal/component/traffic"
)

func newBackend() (traffic.Backend, error) {
	return nil, fmt.Errorf("trafficnetlink: not supported on %s", runtime.GOOS)
}

func registerReadOnlyReader() {}
