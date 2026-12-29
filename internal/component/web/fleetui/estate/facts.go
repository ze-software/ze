// Design: docs/architecture/fleet-interface.md -- the facts the hub holds about each device, by name
// Related: reports.go -- the inventory and the health, read through this file
// Related: samples.go -- the last samples, read through this file
// Related: estate.go -- runs a command, and tells an unknown device from a refusal
//
// A command that answers one row for each device answers the same row alone when
// a filter names the device. So one reader serves the batch and the question
// about one device, and both answer the same facts.

package estate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/configtext"
)

// deviceFact is what one row says about one device.
type deviceFact[V any] struct {
	name string
	// held is false for a row that holds no fact of the estate: the device
	// reported nothing, or the configuration no longer declares it. value then
	// means nothing.
	held  bool
	value V
}

// factQuestion is one command that answers a row R for each device, and how to
// read the fact V out of a row.
type factQuestion[R, V any] struct {
	command string
	// filter is what follows the command to ask for one device. The name of the
	// device follows it.
	filter string
	read   func(row *R) (deviceFact[V], error)
}

// selectedRows is the answer of a command with a filter behind it.
type selectedRows[R any] struct {
	Data field[[]R] `json:"data"`
}

// all answers the fact of every device that has one, by name, as the account of
// runner. One row it cannot read makes the whole answer an operator error.
func (question *factQuestion[R, V]) all(ctx context.Context, runner commandRunner) (map[string]V, error) {
	text, err := run(ctx, runner, question.command)
	if err != nil {
		return nil, err
	}

	var rows []R
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		return nil, answerUnreadable(question.command, err)
	}
	if rows == nil {
		return nil, answerUnreadable(question.command, errors.New("the answer holds no list"))
	}

	facts := make(map[string]V, min(len(rows), fleetui.DevicesMax))
	for index := range rows {
		fact, err := question.read(&rows[index])
		if err != nil {
			return nil, answerUnreadable(question.command, err)
		}
		if !fact.held {
			continue
		}
		if len(facts) == fleetui.DevicesMax {
			return nil, tooManyDevices()
		}
		facts[fact.name] = fact.value
	}

	return facts, nil
}

// of answers the fact of one device as the account of runner. The zero value,
// with no error, is a device that has none, or a name the estate does not hold:
// which devices exist is the answer of the estate part.
func (question *factQuestion[R, V]) of(ctx context.Context, runner commandRunner, name string) (V, error) {
	value, _, err := question.ofChecked(ctx, runner, name)

	return value, err
}

// ofChecked is of, additionally reporting unknown when the device is confirmed
// absent or hidden from runner so compound callers can stop without a second
// unknown-device check.
func (question *factQuestion[R, V]) ofChecked(ctx context.Context, runner commandRunner, name string) (value V, unknown bool, err error) {
	var none V

	line := question.command + question.filter + configtext.QuoteCommandWord(name)
	text, refusal := run(ctx, runner, line)
	if refusal != nil {
		cause := unknownOrRefused(ctx, runner, name, refusal)
		if errors.Is(cause, fleetui.ErrObjectUnknown) {
			return none, true, nil
		}
		return none, false, cause
	}

	var answer selectedRows[R]
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return none, false, answerUnreadable(line, err)
	}
	if !answer.Data.held {
		return none, false, answerUnreadable(line, errors.New(`the answer has no "data"`))
	}
	rows := answer.Data.value
	if len(rows) == 0 {
		return none, false, nil
	}
	if len(rows) > 1 {
		return none, false, answerUnreadable(line, fmt.Errorf("the answer holds %d devices, and one was asked for", len(rows)))
	}
	fact, err := question.read(&rows[0])
	if err != nil {
		return none, false, answerUnreadable(line, err)
	}
	if fact.name != name {
		return none, false, answerUnreadable(line, fmt.Errorf("the answer is about the device %q", fact.name))
	}
	if !fact.held {
		return none, false, nil
	}

	return fact.value, false, nil
}

// rowKey is one key a row must hold, and whether it held it.
type rowKey struct {
	key  string
	held bool
}

// requireKeys refuses a row that lacks one of keys, or whose device has no name.
// It names the device when the row does.
func requireKeys(name field[string], keys ...rowKey) error {
	if !name.held {
		return errors.New("a row names no device")
	}
	if name.value == "" {
		return errors.New("a device has an empty name")
	}
	for _, column := range keys {
		if !column.held {
			return fmt.Errorf("the device %q has no %q", name.value, column.key)
		}
	}

	return nil
}
