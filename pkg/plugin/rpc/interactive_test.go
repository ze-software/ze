package rpc

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSessionMessagesRoundTrip verifies all seven interactive session RPC
// messages encode to one compact JSON line and decode back to the same value,
// and enforces boundary limits on chunk size, terminal dimensions, and EOF.
//
// VALIDATES: compact single-line round-trip for interactive-open,
// interactive-input, interactive-resize, interactive-signal, interactive-close,
// interactive-output, and interactive-exit, plus numeric/chunk boundary checks.
// PREVENTS: embedded newlines breaking line-framed RPC transport or unbounded
// chunks and terminal sizes bypassing wire validation.
func TestSessionMessagesRoundTrip(t *testing.T) {
	t.Parallel()

	chunk1, err := EncodeInteractiveChunk([]byte("hello\nworld"))
	require.NoError(t, err)
	chunkOut, err := EncodeInteractiveChunk([]byte("output bytes"))
	require.NoError(t, err)
	exitZero := 0

	t.Run("interactive-open", func(t *testing.T) {
		t.Parallel()
		in := InteractiveOpenInput{
			SessionID:     "sess-1",
			Command:       "request container shell",
			Args:          []string{"name", "web"},
			Caller:        "admin",
			Surface:       "ssh",
			RemoteAddress: "192.0.2.10:51234",
			Terminal: &InteractiveTerminalDecl{
				Term: "xterm-256color",
				Cols: 120,
				Rows: 40,
			},
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveOpenInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)

		tooLong := in
		tooLong.RemoteAddress = string(bytes.Repeat([]byte{'a'}, 129))
		require.Error(t, tooLong.Validate())

		out := InteractiveOpenOutput{
			IdleTimeoutSeconds:     900,
			AbsoluteTimeoutSeconds: 28800,
		}
		outLine, outEncErr := EncodeInteractiveMessage(out)
		require.NoError(t, outEncErr)
		assert.Equal(t, -1, bytes.IndexAny(outLine, "\r\n"))

		gotOut, outDecErr := DecodeInteractiveMessage[InteractiveOpenOutput](outLine)
		require.NoError(t, outDecErr)
		assert.Equal(t, out, gotOut)
	})

	t.Run("interactive-input", func(t *testing.T) {
		t.Parallel()
		in := InteractiveInputInput{
			SessionID: "sess-1",
			Data:      chunk1,
			EOF:       false,
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveInputInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)

		eofOnly := InteractiveInputInput{
			SessionID: "sess-1",
			EOF:       true,
		}
		eofLine, eofEncErr := EncodeInteractiveMessage(eofOnly)
		require.NoError(t, eofEncErr)
		gotEOF, eofDecErr := DecodeInteractiveMessage[InteractiveInputInput](eofLine)
		require.NoError(t, eofDecErr)
		assert.Equal(t, eofOnly, gotEOF)
	})

	t.Run("interactive-resize", func(t *testing.T) {
		t.Parallel()
		in := InteractiveResizeInput{
			SessionID: "sess-1",
			Cols:      80,
			Rows:      24,
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveResizeInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)
	})

	t.Run("interactive-signal", func(t *testing.T) {
		t.Parallel()
		in := InteractiveSignalInput{
			SessionID: "sess-1",
			Signal:    "INT",
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveSignalInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)
	})

	t.Run("interactive-close", func(t *testing.T) {
		t.Parallel()
		in := InteractiveCloseInput{
			SessionID: "sess-1",
			Reason:    "operator-closed",
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveCloseInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)
	})

	t.Run("interactive-output", func(t *testing.T) {
		t.Parallel()
		in := InteractiveOutputInput{
			SessionID: "sess-1",
			Stream:    "pty",
			Data:      chunkOut,
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveOutputInput](line)
		require.NoError(t, decErr)
		assert.Equal(t, in, got)
	})

	t.Run("interactive-exit", func(t *testing.T) {
		t.Parallel()
		in := InteractiveExitInput{
			SessionID:  "sess-1",
			ExitStatus: &exitZero,
			Reason:     "exited",
		}
		line, encErr := EncodeInteractiveMessage(in)
		require.NoError(t, encErr)
		assert.Equal(t, -1, bytes.IndexAny(line, "\r\n"))

		got, decErr := DecodeInteractiveMessage[InteractiveExitInput](line)
		require.NoError(t, decErr)
		require.NotNil(t, got.ExitStatus)
		assert.Equal(t, 0, *got.ExitStatus)
		assert.Equal(t, in.Reason, got.Reason)
		assert.Equal(t, in.SessionID, got.SessionID)
	})

	t.Run("chunk-size-boundaries", func(t *testing.T) {
		t.Parallel()
		_, errZero := EncodeInteractiveChunk(nil)
		require.Error(t, errZero)

		encOne, errOne := EncodeInteractiveChunk([]byte{0x41})
		require.NoError(t, errOne)
		decOne, errDecOne := DecodeInteractiveChunk(encOne, false)
		require.NoError(t, errDecOne)
		assert.Equal(t, []byte{0x41}, decOne)

		maxBuf := bytes.Repeat([]byte{0x5a}, InteractiveChunkMaxBytes)
		encMax, errMax := EncodeInteractiveChunk(maxBuf)
		require.NoError(t, errMax)
		decMax, errDecMax := DecodeInteractiveChunk(encMax, false)
		require.NoError(t, errDecMax)
		assert.Equal(t, maxBuf, decMax)

		overBuf := bytes.Repeat([]byte{0x5a}, InteractiveChunkMaxBytes+1)
		_, errOver := EncodeInteractiveChunk(overBuf)
		require.Error(t, errOver)

		_, errEmptyNoEOF := DecodeInteractiveChunk("", false)
		require.Error(t, errEmptyNoEOF)

		emptyEOF, errEmptyEOF := DecodeInteractiveChunk("", true)
		require.NoError(t, errEmptyEOF)
		assert.Empty(t, emptyEOF)
	})

	t.Run("terminal-dimension-boundaries", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateInteractiveDimensions(0, 24))
		require.Error(t, ValidateInteractiveDimensions(1001, 24))
		require.Error(t, ValidateInteractiveDimensions(80, 0))
		require.Error(t, ValidateInteractiveDimensions(80, 1001))
		require.NoError(t, ValidateInteractiveDimensions(1, 1))
		require.NoError(t, ValidateInteractiveDimensions(1000, 1000))
	})

	t.Run("closed-sets-and-exit-exclusivity", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateInteractiveStream("aux"))
		require.Error(t, ValidateInteractiveSignal("SEGV"))
		require.Error(t, ValidateInteractiveEndReason("unknown"))
		require.Error(t, ValidateInteractiveOneShot(""))
		require.Error(t, ValidateInteractiveOneShot("streaming"))
		require.NoError(t, ValidateInteractiveOneShot(InteractiveOneShotBounded))

		both := InteractiveExitInput{
			SessionID:  "sess-1",
			ExitStatus: &exitZero,
			Signal:     "TERM",
			Reason:     "signaled",
		}
		require.Error(t, both.Validate())

		emptyInput := InteractiveInputInput{
			SessionID: "sess-1",
			EOF:       false,
		}
		require.Error(t, emptyInput.Validate())
	})
}
