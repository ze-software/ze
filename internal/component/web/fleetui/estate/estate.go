// Design: docs/architecture/fleet-interface.md -- the estate part over the hub's own commands
// Detail: row.go -- one row of the answer, read into a device
// Related: facts.go -- the facts about each device, asked through run
// Related: register.go -- registers the part
// Related: ../viewer.go -- the viewer whose account every command here runs as

// Package estate answers the fleet pages from the hub's own commands. It asks
// the command dispatcher as the account of the request, so the account's
// profile decides what the pages show.
package estate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two commands the part runs. The device's name follows the second.
const (
	devicesCommand     = "show fleet devices"
	deviceCommandStart = "show fleet device | limit name "
)

// doctorFix is the fix of a failure the hub knows more about than the page.
const doctorFix = "ze show doctor"

// Part is the estate part of a hub (fleetui.EstatePart). It holds no account
// and no dispatcher: it reads both from the viewer of each request, so one
// Part serves every account. Safe for concurrent use.
type Part struct {
	now      func() time.Time
	hostname func() (string, error)
	schema   func() (*config.Schema, error)
}

// New answers the estate part of the hub this process is.
func New() Part {
	return Part{now: time.Now, hostname: os.Hostname, schema: config.YANGSchema}
}

// commandRunner runs one command as the account of a request. A
// fleetui.Viewer is one.
type commandRunner interface {
	Dispatch(ctx context.Context, line string) (*plugin.Response, error)
}

// Now answers the hub's clock.
func (part Part) Now(context.Context) (time.Time, error) {
	return part.now(), nil
}

// Estate names the estate after the host this hub runs on. A name that cannot
// be read, or that is blank, is an operator error.
func (part Part) Estate(context.Context) (fleetui.Estate, error) {
	name, err := part.hostname()
	if err != nil {
		return fleetui.Estate{}, hostnameUnreadable(err)
	}
	if strings.TrimSpace(name) == "" {
		return fleetui.Estate{}, hostnameUnreadable(errors.New("the system answered an empty host name"))
	}

	return fleetui.Estate{Name: name}, nil
}

// Devices answers every device the hub declares and the viewer may see. An
// answer it cannot read in full is an operator error, never a shorter list.
func (part Part) Devices(ctx context.Context) ([]fleetui.Device, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return declaredDevices(ctx, viewer)
}

// Device answers one device the hub declares and the viewer may see. Any other
// name is fleetui.DeviceUnknownError.
func (part Part) Device(ctx context.Context, name string) (fleetui.Device, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.Device{}, err
	}

	return declaredDevice(ctx, viewer, name)
}

// declaredDevices reads the device list as the account of runner. A device
// that was removed from the hub's configuration is left out: the command still
// lists it for its history, and it is no longer part of the estate.
func declaredDevices(ctx context.Context, runner commandRunner) ([]fleetui.Device, error) {
	text, err := run(ctx, runner, devicesCommand)
	if err != nil {
		return nil, err
	}

	var rows []deviceRow
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		return nil, answerUnreadable(devicesCommand, err)
	}
	if rows == nil {
		return nil, answerUnreadable(devicesCommand, errors.New("the answer holds no list"))
	}

	devices := make([]fleetui.Device, 0, min(len(rows), fleetui.DevicesMax))
	for i := range rows {
		device, declared, err := rows[i].device()
		if err != nil {
			return nil, answerUnreadable(devicesCommand, err)
		}
		if !declared {
			continue
		}
		if len(devices) == fleetui.DevicesMax {
			return nil, tooManyDevices()
		}
		devices = append(devices, device)
	}

	return devices, nil
}

// declaredDevice reads one device as the account of runner. The hub refuses an
// unknown name with text alone, so a refusal is told apart from an unknown
// device by the device list, never by the words of the refusal.
func declaredDevice(ctx context.Context, runner commandRunner, name string) (fleetui.Device, error) {
	line := deviceCommandStart + configtext.QuoteCommandWord(name)
	text, refusal := run(ctx, runner, line)
	if refusal != nil {
		return fleetui.Device{}, unknownOrRefused(ctx, runner, name, refusal)
	}

	var row deviceRow
	if err := json.Unmarshal([]byte(text), &row); err != nil {
		return fleetui.Device{}, answerUnreadable(line, err)
	}
	device, declared, err := row.device()
	if err != nil {
		return fleetui.Device{}, answerUnreadable(line, err)
	}
	if !declared {
		return fleetui.Device{}, fleetui.DeviceUnknownError(name)
	}

	return device, nil
}

// unknownOrRefused answers DeviceUnknownError when the device list can be read
// and does not hold name, and refusal in every other case.
func unknownOrRefused(ctx context.Context, runner commandRunner, name string, refusal error) error {
	if errors.Is(refusal, fleetui.ErrUnauthorized) {
		return refusal
	}
	devices, err := declaredDevices(ctx, runner)
	if err != nil {
		return refusal
	}
	for i := range devices {
		if devices[i].Name == name {
			return refusal
		}
	}

	return fleetui.DeviceUnknownError(name)
}

// run answers the JSON text of one command. A refusal by the hub is an
// operator error in the hub's own words, whichever way the hub reported it.
func run(ctx context.Context, runner commandRunner, line string) (string, error) {
	response, err := runner.Dispatch(ctx, line)
	if err != nil {
		if _, rendered := errors.AsType[*opererr.Error](err); rendered {
			return "", err
		}
		return "", commandFailed(line, err)
	}
	if response == nil {
		return "", commandFailed(line, errors.New("the hub gave no answer"))
	}
	if response.Status == plugin.StatusError {
		refusal, err := opererr.FromRendered(response.Error)
		if err != nil {
			return "", commandFailed(line, errors.New(response.Error))
		}
		return "", refusal
	}

	text, err := plugin.ResponseJSON(response, nil)
	if err != nil {
		return "", answerUnreadable(line, err)
	}

	return text, nil
}

// hostnameUnreadable is the refusal of an estate with no name.
func hostnameUnreadable(cause error) error {
	return opererr.Wrap(cause, "The hub cannot read its own host name.",
		"The fleet pages name the estate after the host the hub runs on, so they show nothing without that name",
		"give the host this hub runs on a name, then reload the page")
}

// commandFailed is the refusal of a command that failed with no complete
// operator error of its own.
func commandFailed(line string, cause error) error {
	return opererr.Wrap(cause, "The hub could not run the command "+line+".",
		"The fleet pages read the estate from this command, so what it holds is not shown until it answers", doctorFix)
}

// answerUnreadable is the refusal of an answer that is not what the command
// answers in this release.
func answerUnreadable(line string, cause error) error {
	return opererr.Wrap(cause, "The fleet pages cannot read the answer of the command "+line+".",
		"The answer does not have the form this release expects, and a page over half of it would be wrong", doctorFix)
}

// tooManyDevices is the refusal of an estate over fleetui.DevicesMax.
func tooManyDevices() error {
	problem := textbuf.New().Str("This hub declares more than ").Int(fleetui.DevicesMax).Str(" devices.").Slice()

	return opererr.New(problem, "The fleet pages show at most that many, and a list cut short would hide the others.",
		"ze "+devicesCommand)
}
