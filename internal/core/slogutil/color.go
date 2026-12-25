// Design: docs/architecture/config/environment.md — structured logging utilities
// Overview: slogutil.go — core logging infrastructure

package slogutil

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/term"

	"github.com/ze-software/ze/internal/core/textbuf"

	"github.com/ze-software/ze/internal/core/env"
)

// Env var registration for color control.
var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.log.color",
	Type:        env.TypeBool,
	Description: "Force color output on (true) or off (false)",
	CLIAliases:  []string{"--color"},
})

const ansiReset = "\033[0m"

// ColorMode selects ANSI color output for a console log stream (`stderr` or
// `stdout`). NO_COLOR, TERM=dumb, and ze.log.color (CLI > env) always override.
type ColorMode string

const (
	// ColorModeAuto enables ANSI color when the destination is a terminal.
	ColorModeAuto ColorMode = "auto"
	// ColorModeTrue forces ANSI color on unless NO_COLOR, TERM=dumb, or ze.log.color disables it.
	ColorModeTrue ColorMode = "true"
	// ColorModeFalse forces ANSI color off unless ze.log.color enables it.
	ColorModeFalse ColorMode = "false"
)

// colorHandler wraps slog.TextHandler to add ANSI colors to terminal output.
// Keys, timestamps, severity, and structured values have distinct styles.
type colorHandler struct {
	inner   slog.Handler
	writer  io.Writer
	mu      *sync.Mutex
	buf     *bytes.Buffer
	palette logPalette
	// terminal holds the detected terminal state for a console destination.
	// A nil value selects unconditional color.
	terminal  *bool
	colorMode ColorMode
}

func newColorHandler(w io.Writer, opts *slog.HandlerOptions) *colorHandler {
	buf := &bytes.Buffer{}
	return &colorHandler{
		inner:     slog.NewTextHandler(buf, opts),
		writer:    w,
		mu:        &sync.Mutex{},
		buf:       buf,
		palette:   ansiLogPalette,
		colorMode: ColorModeAuto,
	}
}

func newConsoleHandler(w io.Writer, opts *slog.HandlerOptions) *colorHandler {
	return newConsoleHandlerWithMode(w, opts, ColorModeAuto)
}

func newConsoleHandlerWithMode(w io.Writer, opts *slog.HandlerOptions, mode ColorMode) *colorHandler {
	handler := newColorHandler(w, opts)
	terminal := isLogTerminal(w)
	handler.terminal = &terminal
	handler.palette = consoleLogPalette()
	if mode == "" {
		mode = ColorModeAuto
	}
	handler.colorMode = mode
	return handler
}

func (h *colorHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *colorHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.buf.Reset()
	if err := h.inner.Handle(ctx, r); err != nil {
		return err
	}

	if h.terminal != nil && !useColorWithMode(*h.terminal, h.colorMode) {
		_, err := h.writer.Write(h.buf.Bytes())
		return err
	}

	colored := h.palette.colorizeLine(h.buf.String(), r.Level)
	_, err := io.WriteString(h.writer, colored)
	return err
}

func (h *colorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &colorHandler{
		inner:     h.inner.WithAttrs(attrs),
		writer:    h.writer,
		mu:        h.mu,
		buf:       h.buf,
		palette:   h.palette,
		terminal:  h.terminal,
		colorMode: h.colorMode,
	}
}

func (h *colorHandler) WithGroup(name string) slog.Handler {
	return &colorHandler{
		inner:     h.inner.WithGroup(name),
		writer:    h.writer,
		mu:        h.mu,
		buf:       h.buf,
		palette:   h.palette,
		terminal:  h.terminal,
		colorMode: h.colorMode,
	}
}

// colorizeLine adds ANSI color codes to a slog text format line.
func (p logPalette) colorizeLine(line string, level slog.Level) string {
	if line == "" {
		return line
	}

	hasNewline := line[len(line)-1] == '\n'
	if hasNewline {
		line = line[:len(line)-1]
	}

	var b textbuf.Buffer
	b.Grow(len(line) + 80)

	pos := 0
	first := true

	for pos < len(line) {
		if !first {
			b.Byte(' ')
		}
		first = false

		rest := line[pos:]
		keyStart := 0
		if rest[0] == '"' {
			keyStart = findClosingQuote(rest, 1) + 1
		}
		eqIdx := strings.IndexByte(rest[keyStart:], '=')
		if eqIdx == -1 {
			b.Str(rest)
			break
		}
		eqIdx += keyStart

		key := rest[:eqIdx]

		writeLogSpan(&b, p.key, rest[:eqIdx+1])

		valueStart := eqIdx + 1
		var valueEnd int

		if valueStart < len(rest) && rest[valueStart] == '"' {
			end := findClosingQuote(rest, valueStart+1)
			if end == -1 {
				valueEnd = len(rest)
			} else {
				valueEnd = end + 1
			}
		} else {
			spIdx := strings.IndexByte(rest[valueStart:], ' ')
			if spIdx == -1 {
				valueEnd = len(rest)
			} else {
				valueEnd = valueStart + spIdx
			}
		}

		value := rest[valueStart:valueEnd]

		if key == slog.TimeKey {
			p.writeLogTime(&b, value)
		} else {
			writeLogSpan(&b, p.valueStyle(key, value, level), value)
		}

		pos += valueEnd
		if pos < len(line) && line[pos] == ' ' {
			pos++
		}
	}

	if hasNewline {
		b.Byte('\n')
	}

	return b.String()
}

func writeLogSpan(b *textbuf.Buffer, style, value string) {
	if style == "" {
		b.Str(value)
		return
	}
	b.Str(style).Str(value).Str(ansiReset)
}

// writeLogTime styles the date and clock within an RFC 3339 timestamp.
func (p logPalette) writeLogTime(b *textbuf.Buffer, value string) {
	const dateEnd, clockEnd = len("2006-01-02"), len("2006-01-02T15:04:05")
	if len(value) <= clockEnd || value[dateEnd] != 'T' ||
		value[dateEnd+3] != ':' || value[dateEnd+6] != ':' {
		b.Str(value)
		return
	}
	zoneOffset := strings.IndexAny(value[clockEnd:], "Z+-")
	if zoneOffset < 0 {
		b.Str(value)
		return
	}
	zoneStart := clockEnd + zoneOffset
	writeLogSpan(b, p.date, value[:dateEnd])
	b.Byte('T')
	writeLogSpan(b, p.clock, value[dateEnd+1:zoneStart])
	b.Str(value[zoneStart:])
}

func (p logPalette) valueStyle(key, value string, level slog.Level) string {
	switch key {
	case slog.LevelKey:
		switch {
		case level >= slog.LevelError:
			return p.failure
		case level >= slog.LevelWarn:
			return p.warning
		}
	case subsystemAttrKey, "plugin":
		return p.identity
	case "state", "status":
		switch strings.ToLower(value) {
		case "down", "failed":
			return p.failure
		case "degraded":
			return p.warning
		case "up", "healthy", "success":
			return p.success
		}
	}
	if strings.HasPrefix(value, "\"") {
		return p.quoted
	}
	return ""
}

// UseColor reports whether color output should be used for the given writer.
//
// Precedence (first match wins):
//  1. NO_COLOR env var set -> disabled (no-color.org system standard)
//  2. TERM=dumb -> disabled (system standard)
//  3. ze.log.color set -> use its boolean value (set by --color/--no-color flags or env var)
//  4. term.IsTerminal(fd) -> enabled/disabled based on TTY
func UseColor(w io.Writer) bool {
	return useColor(isLogTerminal(w))
}

func useColor(isTerminal bool) bool {
	return useColorWithMode(isTerminal, ColorModeAuto)
}

func useColorWithMode(isTerminal bool, mode ColorMode) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	if v := env.Get("ze.log.color"); v != "" {
		return env.IsEnabled("ze.log.color")
	}
	switch mode {
	case ColorModeTrue:
		return true
	case ColorModeFalse:
		return false
	case ColorModeAuto:
		return isTerminal
	default:
		// Unset mode falls back to terminal detection.
		return isTerminal
	}
}

type stderrRelay struct {
	pipe, destination *os.File
}

var logStderrRelay atomic.Pointer[stderrRelay]

// SetStderrRelay records the terminal destination of the crash capture pipe.
func SetStderrRelay(pipe, destination *os.File) {
	logStderrRelay.Store(&stderrRelay{pipe: pipe, destination: destination})
}

func isLogTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	if relay := logStderrRelay.Load(); relay != nil && f == relay.pipe {
		f = relay.destination
	}
	return term.IsTerminal(int(f.Fd()))
}
