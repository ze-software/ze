// Design: docs/architecture/host/inventory.md -- runtime FD limit adjustment

//go:build linux

package cmd

import (
	"strconv"
	"syscall"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// leafFDLimit is the leaf of set system file-descriptors (ze-host-set-cmd).
const leafFDLimit = "limit"

func registerSetFD() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-host:set-system-file-descriptors",
			Handler:    handleSetSystemFD,
		},
	)
}

func handleSetSystemFD(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// Value reads the leaf typed bare or after its keyword: the keyed form is
	// what a generated tool sends and what the missing-argument fix names.
	limit, given := validated.Value(leafFDLimit)
	if !given {
		// The model makes the leaf mandatory, so only a call built without it
		// reaches here.
		return plugin.OperatorErrorResponse(opererr.New(
			"set system file-descriptors: no limit given",
			"the command sets the limit on open descriptors of the daemon, and does nothing without one",
			"set system file-descriptors <limit|max>")), nil
	}

	var current syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &current); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "getrlimit: " + err.Error()}, nil //nolint:nilerr // operational error in Response
	}

	var requested uint64
	if limit == "max" {
		requested = current.Max
	} else {
		var err error
		requested, err = strconv.ParseUint(limit, 10, 64)
		if err != nil || requested == 0 {
			return plugin.OperatorErrorResponse(opererr.New( //nolint:nilerr // invalid input surfaced via Response.Error, not a Go error
				"set system file-descriptors: invalid limit: "+limit,
				"the limit is a count of 1 or more, or the word max for the hard limit",
				"set system file-descriptors max")), nil
		}
		if requested > current.Max {
			return plugin.OperatorErrorResponse(opererr.New(
				"set system file-descriptors: requested "+limit+" exceeds hard limit "+textbuf.StringUint(current.Max),
				"the kernel lets a process raise its soft limit only up to its hard limit",
				"set system file-descriptors max")), nil
		}
	}

	prev := current.Cur
	current.Cur = requested
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &current); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "setrlimit: " + err.Error()}, nil //nolint:nilerr // operational error in Response
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"previous":   prev,
			"current":    requested,
			"hard-limit": current.Max,
		},
	}, nil
}
