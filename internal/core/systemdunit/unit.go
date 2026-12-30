// Design: docs/research/vpp-deployment-reference.md -- fresh systemd unit property queries, timespan parsing, and unit control helpers.

package systemdunit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// showMaxBytes caps `systemctl show` stdout at 64 KiB so a runaway
	// response fails bounded instead of growing memory without limit.
	showMaxBytes   = 64 * 1024
	stderrMaxBytes = 4096
)

// ErrTimespan is the refusal of a value ParseTimespan cannot read.
var ErrTimespan = errors.New("not a systemd time span")

// systemdTimespanUnits are the unit names systemd's format_timespan writes
// (src/basic/time-util.c, systemd 257): y, month, w, d, h, min, s, ms, us. A
// field is split into its number and its unit before the unit is looked up, so
// one unit can never match the tail of another ("3month" ends in "h").
var systemdTimespanUnits = map[string]time.Duration{
	"y":     31557600 * time.Second,
	"month": 2629800 * time.Second,
	"w":     7 * 24 * time.Hour,
	"d":     24 * time.Hour,
	"h":     time.Hour,
	"min":   time.Minute,
	"s":     time.Second,
	"ms":    time.Millisecond,
	"us":    time.Microsecond,
}

var (
	systemctlCommand = func(ctx context.Context, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "systemctl", args...) //nolint:gosec // G204: unit and property arguments validated before invocation
	}
	runSystemctl = defaultRunSystemctl
)

// OutputLimitError reports that systemctl stdout exceeded the configured byte cap.
type OutputLimitError struct {
	Limit int
}

func (e *OutputLimitError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("systemctl output exceeded ").Int(int64(e.Limit)).Str(" bytes").String()
}

// Properties holds raw Key=Value pairs parsed from `systemctl show`,
// preserving the distinction between an absent property and an empty value.
type Properties struct {
	values map[string]string
}

// Get returns the raw string value for key and whether key was present.
func (p Properties) Get(key string) (string, bool) {
	v, ok := p.values[key]
	return v, ok
}

// LoadState returns the LoadState property and whether it was present.
func (p Properties) LoadState() (string, bool) {
	return p.Get("LoadState")
}

// ActiveState returns the ActiveState property and whether it was present.
func (p Properties) ActiveState() (string, bool) {
	return p.Get("ActiveState")
}

// SubState returns the SubState property and whether it was present.
func (p Properties) SubState() (string, bool) {
	return p.Get("SubState")
}

// Result returns the Result property and whether it was present.
func (p Properties) Result() (string, bool) {
	return p.Get("Result")
}

// InvocationID returns the InvocationID property and whether it was present.
func (p Properties) InvocationID() (string, bool) {
	return p.Get("InvocationID")
}

// ControlGroup returns the ControlGroup property and whether it was present.
func (p Properties) ControlGroup() (string, bool) {
	return p.Get("ControlGroup")
}

// NRestarts parses the NRestarts unsigned counter when present; when absent
// it returns 0, false, nil so callers can distinguish missing from zero.
func (p Properties) NRestarts() (uint64, bool, error) {
	raw, ok := p.values["NRestarts"]
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, true, fmt.Errorf("parse NRestarts %q: %w", raw, err)
	}
	return n, true, nil
}

// Restart returns the Restart property and whether it was present.
func (p Properties) Restart() (string, bool) {
	return p.Get("Restart")
}

// RestartUSec parses the RestartUSec property via ParseTimespan when present.
func (p Properties) RestartUSec() (span time.Duration, unlimited, present bool, err error) {
	return p.timespan("RestartUSec")
}

// TimeoutStopUSec parses the TimeoutStopUSec property via ParseTimespan when present.
func (p Properties) TimeoutStopUSec() (span time.Duration, unlimited, present bool, err error) {
	return p.timespan("TimeoutStopUSec")
}

// KillMode returns the KillMode property and whether it was present.
func (p Properties) KillMode() (string, bool) {
	return p.Get("KillMode")
}

// FragmentPath returns the FragmentPath property and whether it was present.
func (p Properties) FragmentPath() (string, bool) {
	return p.Get("FragmentPath")
}

// DropInPaths returns the whitespace-separated DropInPaths entries and whether the property was present.
func (p Properties) DropInPaths() ([]string, bool) {
	return p.fields("DropInPaths")
}

// ExecStart returns the ExecStart property and whether it was present.
func (p Properties) ExecStart() (string, bool) {
	return p.Get("ExecStart")
}

// User returns the User property and whether it was present.
func (p Properties) User() (string, bool) {
	return p.Get("User")
}

// Group returns the Group property and whether it was present.
func (p Properties) Group() (string, bool) {
	return p.Get("Group")
}

// SuccessExitStatus returns the SuccessExitStatus property and whether it was present.
func (p Properties) SuccessExitStatus() (string, bool) {
	return p.Get("SuccessExitStatus")
}

// RestartForceExitStatus returns the RestartForceExitStatus property and whether it was present.
func (p Properties) RestartForceExitStatus() (string, bool) {
	return p.Get("RestartForceExitStatus")
}

// RestartPreventExitStatus returns the RestartPreventExitStatus property and whether it was present.
func (p Properties) RestartPreventExitStatus() (string, bool) {
	return p.Get("RestartPreventExitStatus")
}

// Requires returns the whitespace-separated Requires unit list and whether the property was present.
func (p Properties) Requires() ([]string, bool) {
	return p.fields("Requires")
}

// BindsTo returns the whitespace-separated BindsTo unit list and whether the property was present.
func (p Properties) BindsTo() ([]string, bool) {
	return p.fields("BindsTo")
}

// PartOf returns the whitespace-separated PartOf unit list and whether the property was present.
func (p Properties) PartOf() ([]string, bool) {
	return p.fields("PartOf")
}

func (p Properties) fields(key string) ([]string, bool) {
	raw, ok := p.values[key]
	if !ok {
		return nil, false
	}
	items := strings.Fields(raw)
	if len(items) == 0 {
		return []string{}, true
	}
	return items, true
}

func (p Properties) timespan(key string) (span time.Duration, unlimited, present bool, err error) {
	raw, ok := p.values[key]
	if !ok {
		return 0, false, false, nil
	}
	span, unlimited, err = ParseTimespan(raw)
	return span, unlimited, true, err
}

// ParseProperties splits `systemctl show` Key=Value lines on the first '=',
// preserving empty values and skipping malformed lines without '='.
func ParseProperties(output []byte) Properties {
	values := make(map[string]string)
	for line := range strings.SplitSeq(string(output), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		values[key] = value
	}
	return Properties{values: values}
}

// ParseTimespan reads a span as `systemctl show` prints it ("1min 30s",
// "1min 29.999000s", "500ms", "infinity"): fields of a decimal number and a
// unit, summed. It answers unlimited for infinity, and an error for anything
// else it cannot read, never a zero standing in for an answer.
func ParseTimespan(value string) (span time.Duration, unlimited bool, err error) {
	if value == "infinity" {
		return 0, true, nil
	}
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return 0, false, ErrTimespan
	}
	for _, field := range fields {
		part, ok := timespanField(field)
		if !ok {
			return 0, false, ErrTimespan
		}
		span += part
	}
	return span, false, nil
}

// timespanField reads one "<number><unit>" field of a systemd time span, as
// format_timespan writes it: "1min", "29.999000s", "3month".
func timespanField(field string) (time.Duration, bool) {
	split := strings.IndexFunc(field, func(r rune) bool {
		if r == '.' {
			return false
		}
		if r < '0' {
			return true
		}
		return r > '9'
	})
	if split <= 0 {
		return 0, false
	}
	unit, known := systemdTimespanUnits[field[split:]]
	if !known {
		return 0, false
	}
	amount, err := strconv.ParseFloat(field[:split], 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(amount * float64(unit)), true
}

// Show queries systemd afresh for the named unit properties (never cached).
func Show(ctx context.Context, unit string, properties ...string) (Properties, error) {
	raw, err := ShowRaw(ctx, unit, properties...)
	if err != nil {
		return Properties{}, err
	}
	return ParseProperties(raw), nil
}

// ShowRaw queries systemd afresh via `systemctl show --no-pager` and returns the
// bounded raw property output.
func ShowRaw(ctx context.Context, unit string, properties ...string) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("systemdunit: nil context")
	}
	if err := validateUnitName(unit); err != nil {
		return nil, err
	}
	args := make([]string, 0, 2+2*len(properties)+1)
	args = append(args, "show", "--no-pager")
	for _, prop := range properties {
		if err := validatePropertyName(prop); err != nil {
			return nil, err
		}
		args = append(args, "-p", prop)
	}
	args = append(args, unit)
	return runSystemctl(ctx, showMaxBytes, args...)
}

// Start invokes `systemctl start --no-ask-password <unit>`.
func Start(ctx context.Context, unit string) error {
	return runUnitAction(ctx, "start", unit)
}

// Stop invokes `systemctl stop --no-ask-password <unit>`.
func Stop(ctx context.Context, unit string) error {
	return runUnitAction(ctx, "stop", unit)
}

// ResetFailed invokes `systemctl reset-failed --no-ask-password <unit>`.
func ResetFailed(ctx context.Context, unit string) error {
	return runUnitAction(ctx, "reset-failed", unit)
}

func runUnitAction(ctx context.Context, verb, unit string) error {
	if ctx == nil {
		return errors.New("systemdunit: nil context")
	}
	if err := validateUnitName(unit); err != nil {
		return err
	}
	_, err := runSystemctl(ctx, showMaxBytes, verb, "--no-ask-password", unit)
	return err
}

func validateUnitName(unit string) error {
	if unit == "" {
		return errors.New("systemd unit name is empty")
	}
	if strings.HasPrefix(unit, "-") {
		return fmt.Errorf("systemd unit name %q must not start with '-'", unit)
	}
	for _, r := range unit {
		if err := validateTokenRune(unit, r); err != nil {
			return fmt.Errorf("invalid systemd unit name %q: %w", unit, err)
		}
	}
	return nil
}

func validatePropertyName(prop string) error {
	if prop == "" {
		return errors.New("systemd property name is empty")
	}
	if strings.HasPrefix(prop, "-") {
		return fmt.Errorf("systemd property name %q must not start with '-'", prop)
	}
	for _, r := range prop {
		if err := validateTokenRune(prop, r); err != nil {
			return fmt.Errorf("invalid systemd property name %q: %w", prop, err)
		}
	}
	return nil
}

func validateTokenRune(token string, r rune) error {
	if r < 0x20 {
		return fmt.Errorf("token %q contains control character", token)
	}
	if r == 0x7f {
		return fmt.Errorf("token %q contains control character", token)
	}
	if unicode.IsSpace(r) {
		return fmt.Errorf("token %q contains whitespace", token)
	}
	if r == '/' {
		return fmt.Errorf("token %q contains path separator", token)
	}
	if r == '\\' {
		return fmt.Errorf("token %q contains path separator", token)
	}
	if strings.ContainsRune(";|&`$()<>{}[]*?~\"'!#", r) {
		return fmt.Errorf("token %q contains disallowed character %q", token, r)
	}
	return nil
}

type boundedStderrWriter struct {
	buf []byte
}

func (w *boundedStderrWriter) Write(p []byte) (int, error) {
	if len(w.buf) < stderrMaxBytes {
		rem := min(len(p), stderrMaxBytes-len(w.buf))
		w.buf = append(w.buf, p[:rem]...)
	}
	return len(p), nil
}

func defaultRunSystemctl(ctx context.Context, maxBytes int, args ...string) ([]byte, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := systemctlCommand(runCtx, args...)
	cmd.WaitDelay = 200 * time.Millisecond

	var stderr boundedStderrWriter
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, readErr := io.ReadAll(io.LimitReader(stdout, int64(maxBytes)+1))
	if len(data) > maxBytes {
		cancel()
		_ = stdout.Close() //nolint:errcheck // closing pipe after cap overflow before waiting for exit
		_ = cmd.Wait()     //nolint:errcheck // reaping canceled process after cap overflow
		return nil, &OutputLimitError{Limit: maxBytes}
	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		verb := "command"
		if len(args) > 0 {
			verb = args[0]
		}
		if stderrText := strings.TrimSpace(string(stderr.buf)); stderrText != "" {
			return nil, fmt.Errorf("systemctl %s: %s: %w", verb, stderrText, waitErr)
		}
		return nil, fmt.Errorf("systemctl %s: %w", verb, waitErr)
	}
	return data, nil
}
