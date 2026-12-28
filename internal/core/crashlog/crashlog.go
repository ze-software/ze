// Design: docs/architecture/diagnostics/crash-capture.md -- crash capture for panic diagnostics
//
// Package crashlog captures stderr output (including Go panic traces) and
// forwards it to syslog and a crash file on disk. Init() must be the first
// call in main(), before any other initialization.

package crashlog

import (
	"fmt"
	"io"
	"log/syslog"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/version"
)

var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.crash.dir", Type: "string", Description: "Override crash report directory (autodetected if not set)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.crash.keep", Type: "int", Default: "5", Description: "Number of crash files to retain (1-100)"})
)

var (
	startTime      time.Time
	crashDir       string
	crashKeep      int
	syslogAddr     string
	syslogSource   string
	origStderr     *os.File
	initOnce       sync.Once
	skipPredicates []func(binary string, args []string) bool
)

// RegisterSkipInit registers a predicate checked by ShouldSkipInit before Init
// runs. It lets a short-lived shell callback (such as `le completion words`)
// avoid crash-directory probing, pending-file harvesting, build-info parsing,
// and stderr-pipe relay startup on every keystroke. Call from init() only.
func RegisterSkipInit(fn func(binary string, args []string) bool) {
	if fn == nil {
		return
	}
	skipPredicates = append(skipPredicates, fn)
}

// ShouldSkipInit reports whether any registered predicate asks the entry point
// to skip Init for this invocation.
func ShouldSkipInit(binary string, args []string) bool {
	for _, fn := range skipPredicates {
		if fn(binary, args) {
			return true
		}
	}
	return false
}

func Init() {
	initOnce.Do(func() {
		startTime = time.Now()
		origStderr = os.Stderr
		syslogAddr = env.Get("ze.log.destination")
		syslogSource = env.Get("ze.log.source-address")
		crashDir = resolveCrashDir()
		crashKeep = parseCrashKeep()

		if crashDir != "" {
			harvestPendingCrashes(crashDir, crashKeep)
			if err := armCrashOutput(crashDir); err != nil {
				writeMsg(origStderr, "warning: crash capture: runtime crash file: "+err.Error()+"\n")
			}
		}

		if err := redirectStderr(syslogAddr, syslogSource, crashDir); err != nil {
			writeMsg(origStderr, "warning: crash capture: "+err.Error()+"\n")
		}

		// redirectStderr replaced os.Stderr with the relay pipe. A caller that
		// writes a fatal diagnostic and exits gets no relay, so point env at the
		// real stderr, which descriptor 2 still is.
		env.SetFatalOutput(origStderr)
	})
}

// initForTest is the body SetCrashDirForTest runs inside initOnce in place of
// Init's. It sets the state a crash record needs (the start time the report's
// uptime is measured from, the retention count rotation keeps, the stderr a
// crash-path diagnostic is written to) and nothing that reaches outside the
// test: it resolves no crash directory, arms no runtime crash output, dials no
// syslog, and leaves os.Stderr as it found it. os.Stderr is only read here, so
// a goroutine that reads it at the same moment does not race with this.
func initForTest() {
	startTime = time.Now()
	origStderr = os.Stderr
	crashKeep = parseCrashKeep()
}

// writeMsg writes a message to w, ignoring errors (crash-path output).
//
//nolint:errcheck // crash-path and pre-logger startup output
func writeMsg(w io.Writer, msg string) {
	io.WriteString(w, msg)
}

// HandlePanic captures a panic value, writes a crash report to disk and
// syslog, and prints it to the original stderr. The caller (main.go) is
// responsible for calling os.Exit(2) after this returns.
func HandlePanic(r any) {
	stack := debug.Stack()
	report := buildCrashReport(r, stack)

	if seedCrash != nil {
		writeMsg(seedCrash, report)
	} else if crashDir != "" {
		writeCrashFile(crashDir, crashKeep, report)
	}

	if syslogAddr != "" {
		var msg []byte
		msg = append(msg, "PANIC: "...)
		msg = appendValue(msg, r)
		writeSyslogCrash(syslogAddr, syslogSource, string(msg))
	}

	writeMsg(origStderr, report)
}

// HandleCaughtPanic writes a crash report when a panic was caught by a
// framework (e.g. bubbletea) before Ze's own recover could fire. When
// stderr is redirected to the pipe reader, the reader produces a more
// complete crash file (with the stack trace), so this function only
// writes to syslog. When stderr is not redirected, this function
// writes the crash file directly.
func HandleCaughtPanic(err error) {
	if seedCrash != nil && pipeW == nil {
		writeMsg(seedCrash, buildCrashReport(err, nil))
	}
	if crashDir != "" && pipeW == nil {
		writeCrashFile(crashDir, crashKeep, buildCrashReport(err, nil))
	}

	if syslogAddr != "" {
		errStr := err.Error()
		msg := make([]byte, 0, len("PANIC (caught): ")+len(errStr))
		msg = append(msg, "PANIC (caught): "...)
		msg = append(msg, errStr...)
		writeSyslogCrash(syslogAddr, syslogSource, string(msg))
	}
}

// appendValue appends the panic value v as fmt prints it, so a panic with an
// integer, a struct or a runtime error reaches the report as what it is: the
// value is the operator's first clue, and a placeholder in its place loses it.
// fmt recovers a panic raised by the value's own String or Error method and
// prints it as "%!v(PANIC=String method: ...)", so a defective value cannot
// panic the crash path that reports it.
func appendValue(b []byte, v any) []byte {
	return fmt.Append(b, v)
}

func appendCrashMetadata(b []byte) []byte {
	b = append(b, "=== Ze Crash Report ===\n"...)
	b = append(b, "Time: "...)
	b = append(b, time.Now().UTC().Format(time.RFC3339)...)
	b = append(b, "\nVersion: "...)
	b = append(b, version.Release()...)
	b = append(b, "\nBuild: "...)
	b = append(b, version.BuildDate()...)

	b = appendBuildCommit(b)

	b = append(b, "\nGo: "...)
	b = append(b, runtime.Version()...)
	b = append(b, "\nOS/Arch: "...)
	b = append(b, runtime.GOOS...)
	b = append(b, '/')
	b = append(b, runtime.GOARCH...)
	b = append(b, "\nPID: "...)
	b = strconv.AppendInt(b, int64(os.Getpid()), 10)
	b = append(b, "\nGoroutines: "...)
	b = strconv.AppendInt(b, int64(runtime.NumGoroutine()), 10)
	b = append(b, "\nUptime: "...)
	b = append(b, time.Since(startTime).Truncate(time.Second).String()...)

	b = appendCommand(b)

	b = append(b, '\n')
	return b
}

// appendBuildCommit appends the VCS revision the binary was built from, when the
// build recorded one.
func appendBuildCommit(b []byte) []byte {
	if bi, ok := debug.ReadBuildInfo(); ok {
		var commit string
		var modified bool
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				commit = s.Value
				if len(commit) > 12 {
					commit = commit[:12]
				}
			case "vcs.modified":
				modified = s.Value == "true"
			}
		}
		if commit != "" {
			b = append(b, "\nCommit: "...)
			b = append(b, commit...)
			if modified {
				b = append(b, " (modified)"...)
			}
		}
	}

	return b
}

// hiddenWord stands in a report for a word of the command line that can be a
// secret.
const hiddenWord = "<hidden>"

var (
	// optionShape matches an option without its value: "-f", "--name", or the
	// "--" that ends the options. A value such as "-Xy12" does not match.
	optionShape = regexp.MustCompile(`^(-[A-Za-z]|--|--[a-z][a-z0-9-]*)$`)
	// commandWordShape matches a word that can be a command. A whole command
	// line quoted as one word, and "name=value" typed without its dashes, do
	// not match.
	commandWordShape = regexp.MustCompile(`^[^\s=]+$`)
)

// appendCommand appends the command line the process was started with, without
// the values in it: a report stays on disk and travels in support bundles, and
// a value can be a secret. It prints the program, the command word and the name
// of each option, and hiddenWord for every other word.
//
// It judges a word by its shape and its place alone. No schema is asked: this
// package cannot reach one, and none knows a misspelled option.
//
// The command word is the first word that is no option, as long as no option
// before it can own the words that follow. "--name word" does not say whether
// word is the value of the option or the command, so from there every word is
// hidden: were word the command, the next one would be its argument.
//
// os.Args itself MUST stay as it is, because ze starts itself again with it.
func appendCommand(b []byte) []byte {
	if len(os.Args) == 0 {
		return b
	}
	b = append(b, "\nCommand: "...)
	b = appendProgram(b, os.Args[0])

	commandAhead := true
	optionsEnded := false
	for _, arg := range os.Args[1:] {
		b = append(b, ' ')
		name, value, _ := strings.Cut(arg, "=")
		if !optionsEnded && optionShape.MatchString(name) {
			b = append(b, name...)
			switch {
			case arg == "--":
				optionsEnded = true
			case value == "":
				commandAhead = false
			}
			continue
		}
		if commandAhead && commandWordShape.MatchString(arg) {
			b = append(b, arg...)
		} else {
			b = append(b, hiddenWord...)
		}
		commandAhead = false
	}

	return b
}

// appendProgram appends the name the process was started under, in quotes when
// it holds a blank.
func appendProgram(b []byte, program string) []byte {
	if !needsQuoting(program) {
		return append(b, program...)
	}
	b = append(b, '"')
	b = append(b, program...)
	return append(b, '"')
}

func needsQuoting(s string) bool {
	for i := range len(s) {
		if s[i] == ' ' || s[i] == '\t' {
			return true
		}
	}
	return false
}

func buildCrashReport(panicValue any, stack []byte) string {
	ring := slogutil.GlobalLogRing()
	entries := ring.Recent(64)

	var b []byte
	b = appendCrashMetadata(b)

	b = append(b, "\n=== Panic ===\n"...)
	b = appendValue(b, panicValue)
	b = append(b, '\n')

	if len(stack) > 0 {
		b = append(b, "\n=== Stack Trace ===\n"...)
		b = append(b, stack...)
	}

	if len(entries) > 0 {
		b = append(b, "\n=== Recent Log (last "...)
		b = strconv.AppendInt(b, int64(len(entries)), 10)
		b = append(b, " entries) ===\n"...)
		for i := range entries {
			b = append(b, entries[i].Timestamp.UTC().Format(time.RFC3339)...)
			b = append(b, " ["...)
			b = append(b, entries[i].Level...)
			b = append(b, "] "...)
			if entries[i].Component != "" {
				b = append(b, entries[i].Component...)
				b = append(b, ": "...)
			}
			b = append(b, entries[i].Message...)
			b = append(b, '\n')
		}
	}

	return string(b)
}

func writeSyslogCrash(addr, rawSrc, msg string) {
	w := dialCrashSyslog(addr, rawSrc, syslog.LOG_CRIT|syslog.LOG_DAEMON, nil)
	if w == nil {
		return
	}
	if err := w.Crit(msg); err != nil {
		writeMsg(origStderr, "crash syslog write failed: "+err.Error()+"\n")
	}
	if err := w.Close(); err != nil {
		writeMsg(origStderr, "crash syslog close failed: "+err.Error()+"\n")
	}
}
