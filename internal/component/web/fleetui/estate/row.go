// Design: docs/architecture/fleet-interface.md -- one row of the hub's answer, read into a device
// Overview: estate.go -- the estate part, which reads every row through this file
//
// The row is the public JSON contract of show fleet devices. This package reads
// that JSON as any other client does, and shares no type with the command. So
// a row that lacks a key, or holds a value this release does not know, is
// refused here: a missing key would otherwise read as "not connected" or as a
// version of nothing.

package estate

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// rowKeyRemoved is the row key marking a device removed from configuration.
const rowKeyRemoved = "removed"

// field is one value of a row, and whether the answer held it. A null is not
// held.
type field[T any] struct {
	value T
	held  bool
}

// UnmarshalJSON reads the value. The decoder does not call it for a key the
// answer lacks, so held then stays false.
func (f *field[T]) UnmarshalJSON(text []byte) error {
	if string(text) == "null" {
		return nil
	}
	if err := json.Unmarshal(text, &f.value); err != nil {
		return err
	}
	f.held = true

	return nil
}

// deviceRow is one device of show fleet devices, and the part of show fleet
// device this package reads. A key the command adds is ignored. So is its
// device-version, which is what the device ran before its last fetch and not
// what it runs.
type deviceRow struct {
	Name            field[string]            `json:"name"`
	Connected       field[bool]              `json:"connected"`
	ConfigState     field[string]            `json:"config-state"`
	Labels          field[map[string]string] `json:"labels"`
	HubVersion      field[string]            `json:"hub-version"`
	RunningVersion  field[string]            `json:"running-version"`
	LastFetch       field[string]            `json:"last-fetch"`
	LastFetchResult field[string]            `json:"last-fetch-result"`
	ConnectedSince  field[string]            `json:"connected-since"`
	LastSeen        field[string]            `json:"last-seen"`
	SourceAddress   field[string]            `json:"source-address"`
	EverConnected   field[bool]              `json:"ever-connected"`
	Removed         field[bool]              `json:"removed"`
	Unreadable      field[bool]              `json:"unreadable"`
}

// missingKey names the first key the answer did not hold. missing is false
// when it held them all.
func (row *deviceRow) missingKey() (key string, missing bool) {
	for _, column := range []struct {
		key  string
		held bool
	}{
		{"name", row.Name.held},
		{"connected", row.Connected.held},
		{"config-state", row.ConfigState.held},
		{"labels", row.Labels.held},
		{"hub-version", row.HubVersion.held},
		{"running-version", row.RunningVersion.held},
		{"last-fetch", row.LastFetch.held},
		{"last-fetch-result", row.LastFetchResult.held},
		{"connected-since", row.ConnectedSince.held},
		{"last-seen", row.LastSeen.held},
		{"source-address", row.SourceAddress.held},
		{"ever-connected", row.EverConnected.held},
		{rowKeyRemoved, row.Removed.held},
		{"unreadable", row.Unreadable.held},
	} {
		if !column.held {
			return column.key, true
		}
	}

	return "", false
}

// device answers the device the row describes. declared is false for a device
// that was removed from the hub's configuration, and the device is then zero.
//
// It fills only what the estate part owns. The fields of the device-fact parts
// stay zero, and fleetui.Parts.Devices joins them.
func (row *deviceRow) device() (device fleetui.Device, declared bool, err error) {
	name := row.Name.value
	if key, missing := row.missingKey(); missing {
		if name == "" {
			return fleetui.Device{}, false, fmt.Errorf("a device has no %q", key)
		}

		return fleetui.Device{}, false, fmt.Errorf("the device %q has no %q", name, key)
	}
	if name == "" {
		return fleetui.Device{}, false, errors.New("a device has an empty name")
	}
	if row.Removed.value {
		return fleetui.Device{}, false, nil
	}

	labels, err := sortedLabels(row.Labels.value)
	if err != nil {
		return fleetui.Device{}, false, fmt.Errorf("the device %q: %w", name, err)
	}
	connection, err := row.connection()
	if err != nil {
		return fleetui.Device{}, false, fmt.Errorf("the device %q: %w", name, err)
	}
	config, err := row.config()
	if err != nil {
		return fleetui.Device{}, false, fmt.Errorf("the device %q: %w", name, err)
	}

	return fleetui.Device{
		Name: name, Labels: labels,
		// The hub refuses a configuration that declares a device with no
		// secret, so a declared device has one.
		SecretSet:        true,
		RecordUnreadable: row.Unreadable.value,
		Connection:       connection, Config: config,
	}, true, nil
}

// sortedLabels answers the labels ordered by key, because the answer holds them
// in no order and a page must not change between two reads.
func sortedLabels(held map[string]string) ([]fleetui.Label, error) {
	if len(held) > fleetui.LabelsMax {
		return nil, fmt.Errorf("it has %d labels, and a device has at most %d", len(held), fleetui.LabelsMax)
	}
	labels := make([]fleetui.Label, 0, len(held))
	for key, value := range held {
		labels = append(labels, fleetui.Label{Key: key, Value: value})
	}
	slices.SortFunc(labels, func(a, b fleetui.Label) int { return strings.Compare(a.Key, b.Key) })

	return labels, nil
}

// connection answers the state of the managed connection.
//
// The hub writes last-seen when a connection ends. A hub that stopped without
// ending its connections wrote none for them, so the start of the last
// connection is then the latest time it saw the device, and is what LastSeen
// answers.
func (row *deviceRow) connection() (fleetui.Connection, error) {
	since, err := readTime("connected-since", row.ConnectedSince.value)
	if err != nil {
		return fleetui.Connection{}, err
	}
	seen, err := readTime("last-seen", row.LastSeen.value)
	if err != nil {
		return fleetui.Connection{}, err
	}
	connection := fleetui.Connection{Connected: row.Connected.value, EverConnected: row.EverConnected.value}
	if text := row.SourceAddress.value; text != "" {
		connection.SourceAddr, err = netip.ParseAddr(text)
		if err != nil {
			return fleetui.Connection{}, fmt.Errorf("its source-address is no address: %w", err)
		}
	}

	if connection.Connected {
		if since.IsZero() {
			return fleetui.Connection{}, errors.New("it is connected and has no connected-since")
		}
		connection.Since = since

		return connection, nil
	}
	if !connection.EverConnected {
		return connection, nil
	}

	connection.LastSeen = seen
	if since.After(seen) {
		connection.LastSeen = since
	}
	if connection.LastSeen.IsZero() {
		return fleetui.Connection{}, errors.New("it was connected before and has neither a last-seen nor a connected-since")
	}

	return connection, nil
}

// config answers the state of the configuration.
func (row *deviceRow) config() (fleetui.ConfigFacts, error) {
	state, known := fleetui.ParseConfigState(row.ConfigState.value)
	if !known {
		return fleetui.ConfigFacts{}, fmt.Errorf("its config-state %q is not one this release knows", row.ConfigState.value)
	}
	fetched, err := readTime("last-fetch", row.LastFetch.value)
	if err != nil {
		return fleetui.ConfigFacts{}, err
	}

	return fleetui.ConfigFacts{
		State: state, HubVersion: row.HubVersion.value, DeviceVersion: row.RunningVersion.value,
		Fetched: !fetched.IsZero(), LastFetch: fetched, LastFetchResult: row.LastFetchResult.value,
	}, nil
}

// readTime reads the time under key. The empty text is how the command writes
// a time it does not hold, and reads as the zero time.
func readTime(key, text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("its %s is no time: %w", key, err)
	}

	return at, nil
}
