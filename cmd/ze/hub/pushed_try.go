// Design: docs/architecture/appliance/device-config.md -- a pushed file gets one try
// Design: docs/architecture/storage-backends.md -- the boot record
// Related: main.go -- run takes the pushed text, runYANGConfig runs it and records it once Ze serves.
// Related: config_source.go -- publishBootText, the publication this record shares with an explicit file.

package hub

import (
	"bytes"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config/storage"
)

// PushedTry is a configuration text that this start runs and that the store
// does not hold yet: the text of a file that the start took from the boot
// inbox. Until Ze serves, the stored configuration is unchanged, so a start
// that ends earlier has nothing to undo.
//
// cmd/ze builds it and owns the files. Its fields MUST NOT change once
// TakePushedConfig answered it. Pass it by pointer only.
type PushedTry struct {
	// Text is the bytes of the file, unchanged.
	Text []byte
	// KeptPath is where the operator finds the file when Ze does not keep it.
	KeptPath string
	// OnActive runs once Text is the active version, before any later
	// version is published and before a commit can run. It removes the taken
	// file and reports its own failure.
	OnActive func()
	// OnRecordFailed reports that the store did not record the
	// configuration. The record keeps cause and refuses every commit with it.
	OnRecordFailed func(cause error)

	served atomic.Bool
}

// Served reports whether Ze served with the text of this try. It is what tells
// the launcher that a later end of Ze is no failed try. Safe for concurrent use.
func (t *PushedTry) Served() bool {
	return t.served.Load()
}

// MarkServed records that Ze serves with the text. runYANGConfig calls it when
// every service is up, before the boot record starts. Safe for concurrent use.
func (t *PushedTry) MarkServed() {
	t.served.Store(true)
}

// Record is the boot record of a try. It MUST run once Ze serves, on the view
// storage.BootRecord hands out, so no commit runs before it returns. running is
// the text this start runs: Text, or what a schema evolution made of it.
//
// The order is the contract. Text becomes the active version byte for byte,
// then the taken file goes, then the evolved text becomes the next version. A
// stop between two steps leaves either a taken file that holds the active
// version, or none.
func (t *PushedTry) Record(store storage.Storage, path string, running []byte) error {
	if bootRecordHold != nil {
		bootRecordHold(store)
	}
	if err := t.publish(store, path, running); err != nil {
		t.OnRecordFailed(err)
		return err
	}
	recordBootRecovery(store, path)
	return nil
}

// publish makes Text, then running, the active version of path.
func (t *PushedTry) publish(store storage.Storage, path string, running []byte) error {
	if err := publishBootText(store, path, t.Text); err != nil {
		return err
	}
	t.OnActive()
	if bytes.Equal(running, t.Text) {
		return nil
	}
	return publishBootText(store, path, running)
}

// TakePushedConfig, when set by cmd/ze, is the step that takes the file of the
// boot inbox. run calls it once, after it finished what the last daemon left
// and read the stored configuration, and passes that configuration. It answers
// the text to run in its place, or nil to run the stored one. A start that runs
// an earlier configuration does not call it.
//
// MUST be set before Run is called, and never after.
var TakePushedConfig func(stored []byte) *PushedTry

// activePushedTry is the try of this start, nil when it runs no pushed text.
var activePushedTry atomic.Pointer[PushedTry]

// SetActivePushedTry records the try of this start, or clears it with nil. run
// sets it, and the launcher that reads it after Run returned MUST clear it.
func SetActivePushedTry(try *PushedTry) {
	activePushedTry.Store(try)
}

// ActivePushedTry answers the try of this start, or nil when Ze runs the text
// of the stored configuration or of an explicit file.
func ActivePushedTry() *PushedTry {
	return activePushedTry.Load()
}

// takePushedConfig answers the text this start runs: the one of a taken file,
// or stored.
func takePushedConfig(stored []byte) []byte {
	if TakePushedConfig == nil {
		return stored
	}
	try := TakePushedConfig(stored)
	if try == nil {
		return stored
	}
	SetActivePushedTry(try)
	return try.Text
}
