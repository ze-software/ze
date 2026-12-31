// Design: docs/architecture/api/ipc_protocol.md — batched event delivery
// Overview: framing.go — newline-delimited frame reader/writer

package rpc

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxPoolBufSize is the maximum buffer capacity returned to batchBufPool.
// Buffers that grew beyond this (16x the initial 4KB) are dropped to prevent
// a single large batch from permanently inflating the pool.
const maxPoolBufSize = 64 * 1024

// batchBufPool provides reusable buffers for constructing batch RPC frames.
// New allocates 4KB of capacity; a larger batch grows the buffer by append,
// and maxPoolBufSize decides whether it comes back to the pool.
var batchBufPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, 4096)
		return &buf
	},
}

// OversizedEvent names one event of a batch that fits in no frame.
type OversizedEvent struct {
	Index int // Its place in the batch.
	Size  int // Its encoded size in bytes.
}

// EventsTooLargeError reports a batch (CallBatchRPC) with events that fit in no frame.
// Nothing of the batch was written, and the connection is good. The caller can send the
// batch again without the events it names, so that the peer still gets the others.
//
// errors.Is finds ErrMessageTooLong.
type EventsTooLargeError struct {
	Events []OversizedEvent // Every such event of the batch, in batch order, never empty.
}

func (e *EventsTooLargeError) Error() string {
	var message textbuf.Buffer
	for i, event := range e.Events {
		if i > 0 {
			message.Str(", ")
		}
		message.Str("batch event ").Int(int64(event.Index)).Str(" (").Int(int64(event.Size)).Str(" bytes)")
	}
	return message.Str(" exceeds maximum frame size ").Int(MaxMessageSize).Str(": ").Err(ErrMessageTooLong).String()
}

func (e *EventsTooLargeError) Unwrap() error { return ErrMessageTooLong }

// refuseOversized returns an *EventsTooLargeError when an event of the batch fits in no
// frame, even alone.
func refuseOversized(events [][]byte) error {
	var oversized []OversizedEvent
	for i, event := range events {
		if len(event) > MaxMessageSize-eventDeliveryPrefix {
			oversized = append(oversized, OversizedEvent{Index: i, Size: len(event)})
		}
	}
	if oversized == nil {
		return nil
	}
	return &EventsTooLargeError{Events: oversized}
}

// WriteBatchFrame writes a deliver-batch line to w using a pooled buffer.
// Events must be valid JSON values (strings, objects, arrays, etc.) -- they are
// embedded directly into the events array. Callers must JSON-quote plain text
// events (e.g., via json.Marshal) before passing them here.
// The frame is newline-terminated.
func WriteBatchFrame(w io.Writer, id uint64, events [][]byte) error {
	_, err := writeBatchFrame(w, id, events)
	return err
}

// writeBatchFrame is WriteBatchFrame for a caller that owns the stream. partial
// reports that the write stopped after some of the frame's bytes, so no other
// line may follow on that stream.
func writeBatchFrame(w io.Writer, id uint64, events [][]byte) (partial bool, err error) {
	bp, ok := batchBufPool.Get().(*[]byte)
	if !ok {
		b := make([]byte, 0, 4096)
		bp = &b
	}
	buf := (*bp)[:0]

	// Build line: #<id> ze-plugin-callback:deliver-batch {"events":[...]}
	// appendID writes the id field, so this frame states an id the same way
	// every other line does rather than keeping a second spelling of it.
	buf = appendID(buf, id)
	buf = append(buf, `ze-plugin-callback:deliver-batch {"events":[`...)
	for i, event := range events {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, event...)
	}
	buf = append(buf, "]}\n"...)

	n, err := w.Write(buf)
	if err == nil && n != len(buf) {
		err = io.ErrShortWrite
	}
	partial = n > 0 && n < len(buf)

	// Don't return oversized buffers to pool (prevents memory leak from large batches).
	if cap(buf) <= maxPoolBufSize {
		*bp = buf[:0]
		batchBufPool.Put(bp)
	}

	if err != nil {
		return partial, fmt.Errorf("write batch frame: %w", err)
	}
	return false, nil
}

// ParseBatchEvents extracts individual event payloads from deliver-batch params.
// Each returned json.RawMessage references the parsed buffer.
func ParseBatchEvents(params []byte) ([]json.RawMessage, error) {
	var input struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, fmt.Errorf("unmarshal batch events: %w", err)
	}
	return input.Events, nil
}
