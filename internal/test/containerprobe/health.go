// Design: docs/architecture/container/runtime.md -- host-side health-check verification modes
// Related: register.go -- registers health-wait, doctor-absent, session-count, and metrics-absent
// Related: shell_modes.go -- container-side mini-shell subcommands driven by health-check tests
// Related: stages.go -- reuses zeCLI and oneLine
// Related: talk.go -- reuses commandDoctorJSON and doctorStep

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	commandExtensivePrefix  = "show container list | limit name "
	commandExtensiveSuffix  = " | extensive | json"
	commandSessionListJSON  = "show container session list | json"
	healthAbsentToken       = "absent"
	healthPresentToken      = "present"
	healthHTTPTimeout       = 10 * time.Second
	healthMaxMetricsReadCap = 8 << 20
	healthSnapshotParts     = 3
)

type healthCheckDetail struct {
	Command             string `json:"command"`
	Interval            uint16 `json:"interval"`
	Timeout             uint16 `json:"timeout"`
	Retries             uint8  `json:"retries"`
	StartPeriod         uint16 `json:"start-period"`
	Status              string `json:"status"`
	ConsecutiveFailures int    `json:"consecutive-failures"`
	LastCheck           string `json:"last-check"`
	LastExitStatus      *int   `json:"last-exit-status"`
	LastOutput          string `json:"last-output"`
	LastError           string `json:"last-error"`
}

type healthRow struct {
	Name        string             `json:"name"`
	State       string             `json:"state"`
	Health      string             `json:"health"`
	ProcessID   int                `json:"process-id"`
	Since       string             `json:"since"`
	HealthCheck *healthCheckDetail `json:"health-check"`
}

type healthSnapshot struct {
	pid       int
	since     string
	lastCheck string
}

type healthWaitSpec struct {
	name            string
	wantState       string
	wantStatus      string
	hasFailures     bool
	wantFailures    int
	hasMinFailures  bool
	wantMinFailures int
	hasInterval     bool
	wantInterval    uint16
	hasRetries      bool
	wantRetries     uint8
	wantExit        string
	wantOutput      string
	hasOutputMax    bool
	outputMaxBytes  int
	outputClean     bool
	wantError       string
	wantLastCheck   string
	savePath        string
	sameRun         *healthSnapshot
	checkAfter      time.Time
	hasCheckAfter   bool
}

// runHealthWait polls `show container list | limit name <name> | extensive | json`
// until every requested predicate holds on the same snapshot.
func runHealthWait(args []string) int {
	name := args[0]
	secs, err := parsePositiveSeconds("health-wait", args[1])
	if err != nil {
		fail(err.Error())
	}
	spec, err := parseHealthWaitSpec(name, args[2:])
	if err != nil {
		fail("health-wait: " + err.Error())
	}
	cmd := commandExtensivePrefix + name + commandExtensiveSuffix
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	for {
		row, matched, reason := probeHealthOnce(cmd, name, &spec)
		if matched {
			if spec.savePath != "" {
				if saveErr := saveHealthSnapshot(spec.savePath, &row); saveErr != nil {
					fmt.Println("probe: FAIL save snapshot: " + saveErr.Error())
					return 1
				}
			}
			printHealthMatch(&row)
			return 0
		}
		if time.Now().After(deadline) {
			fmt.Println("probe: FAIL health-wait for " + name + " timed out after " + args[1] + "s; last: " + reason)
			return 1
		}
		time.Sleep(doctorStep)
	}
}

func probeHealthOnce(cmd, name string, spec *healthWaitSpec) (healthRow, bool, string) {
	answer, cliErr := zeCLI(cmd)
	if cliErr != nil {
		return healthRow{}, false, cliErr.Error()
	}
	row, found, parseErr := decodeHealthRow(answer, name)
	if parseErr != nil {
		return healthRow{}, false, parseErr.Error() + ": " + oneLine(answer)
	}
	if !found {
		return healthRow{}, false, "no row for " + name + " in " + oneLine(answer)
	}
	if reason := matchHealthRow(&row, spec); reason != "" {
		return healthRow{}, false, reason
	}
	return row, true, ""
}

func printHealthMatch(row *healthRow) {
	status := row.Health
	if status == "" {
		status = healthAbsentToken
	}
	fmt.Println("probe: health-wait matched " + row.Name + " state=" + row.State + " health=" + status +
		" pid=" + strconv.Itoa(row.ProcessID) + " since=" + row.Since)
	if row.HealthCheck == nil {
		return
	}
	fmt.Println("probe: health-check status=" + row.HealthCheck.Status +
		" consecutive-failures=" + strconv.Itoa(row.HealthCheck.ConsecutiveFailures) +
		" interval=" + strconv.Itoa(int(row.HealthCheck.Interval)) +
		" retries=" + strconv.Itoa(int(row.HealthCheck.Retries)) +
		" last-check=" + row.HealthCheck.LastCheck)
}

func parsePositiveSeconds(mode, raw string) (int, error) {
	secs, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errors.New(mode + ": invalid seconds " + strconv.Quote(raw) + ": " + err.Error())
	}
	if secs < 1 {
		return 0, errors.New(mode + ": seconds must be at least 1, got " + raw)
	}
	return secs, nil
}

func parseHealthWaitSpec(name string, pairs []string) (healthWaitSpec, error) {
	spec := healthWaitSpec{name: name}
	for _, pair := range pairs {
		key, val, ok := strings.Cut(pair, "=")
		if !ok {
			return healthWaitSpec{}, errors.New("expected key=value, got " + strconv.Quote(pair))
		}
		if err := applyHealthPredicate(&spec, key, val); err != nil {
			return healthWaitSpec{}, err
		}
	}
	return spec, nil
}

func applyHealthPredicate(spec *healthWaitSpec, key, val string) error {
	switch key {
	case "state":
		spec.wantState = val
	case "status":
		spec.wantStatus = val
	case "failures":
		n, err := strconv.Atoi(val)
		if err != nil {
			return errors.New("invalid failures value " + strconv.Quote(val))
		}
		spec.hasFailures = true
		spec.wantFailures = n
	case "min-failures":
		n, err := strconv.Atoi(val)
		if err != nil {
			return errors.New("invalid min-failures value " + strconv.Quote(val))
		}
		spec.hasMinFailures = true
		spec.wantMinFailures = n
	case "interval":
		n, err := strconv.ParseUint(val, 10, 16)
		if err != nil {
			return errors.New("invalid interval value " + strconv.Quote(val))
		}
		spec.hasInterval = true
		spec.wantInterval = uint16(n)
	case "retries":
		n, err := strconv.ParseUint(val, 10, 8)
		if err != nil {
			return errors.New("invalid retries value " + strconv.Quote(val))
		}
		spec.hasRetries = true
		spec.wantRetries = uint8(n)
	case "last-exit-status":
		spec.wantExit = val
	case "last-output":
		spec.wantOutput = val
	case "last-output-max-bytes":
		n, err := strconv.Atoi(val)
		if err != nil {
			return errors.New("invalid last-output-max-bytes value " + strconv.Quote(val))
		}
		spec.hasOutputMax = true
		spec.outputMaxBytes = n
	case "last-output-clean":
		if val != "true" {
			return errors.New("last-output-clean accepts only true, got " + strconv.Quote(val))
		}
		spec.outputClean = true
	case "last-error":
		spec.wantError = val
	case "last-check":
		spec.wantLastCheck = val
	case "save":
		spec.savePath = val
	case "same-run":
		snap, err := loadHealthSnapshot(val)
		if err != nil {
			return errors.New("read same-run snapshot: " + err.Error())
		}
		spec.sameRun = &snap
	case "check-after":
		snap, err := loadHealthSnapshot(val)
		if err != nil {
			return errors.New("read check-after snapshot: " + err.Error())
		}
		ts, err := time.Parse(time.RFC3339Nano, snap.lastCheck)
		if err != nil {
			return errors.New("invalid saved last-check timestamp " + strconv.Quote(snap.lastCheck) + ": " + err.Error())
		}
		spec.checkAfter = ts
		spec.hasCheckAfter = true
	default:
		return errors.New("unknown predicate " + strconv.Quote(key))
	}
	return nil
}

func decodeHealthRow(answer []byte, name string) (healthRow, bool, error) {
	var rows []healthRow
	if err := json.Unmarshal(answer, &rows); err != nil {
		var doc struct {
			Containers []healthRow `json:"containers"`
		}
		if docErr := json.Unmarshal(answer, &doc); docErr != nil {
			return healthRow{}, false, err
		}
		rows = doc.Containers
	}
	for _, row := range rows {
		if row.Name == name {
			return row, true, nil
		}
	}
	return healthRow{}, false, nil
}

func matchHealthRow(row *healthRow, spec *healthWaitSpec) string {
	if spec.wantState != "" && row.State != spec.wantState {
		return "state=" + row.State + " want " + spec.wantState
	}
	if spec.sameRun != nil {
		if row.ProcessID != spec.sameRun.pid {
			return "process-id=" + strconv.Itoa(row.ProcessID) + " want " + strconv.Itoa(spec.sameRun.pid)
		}
		if row.Since != spec.sameRun.since {
			return "since=" + row.Since + " want " + spec.sameRun.since
		}
	}
	if spec.wantStatus == healthAbsentToken {
		if row.Health != "" {
			return "health=" + row.Health + " want absent"
		}
		if row.HealthCheck != nil {
			return "health-check object still present"
		}
		return ""
	}
	if spec.wantStatus != "" {
		if row.Health != spec.wantStatus {
			return "health=" + row.Health + " want " + spec.wantStatus
		}
	}
	return matchHealthDetail(row.HealthCheck, spec)
}

func matchHealthDetail(detail *healthCheckDetail, spec *healthWaitSpec) string {
	needsDetail := spec.wantStatus != "" || spec.hasFailures || spec.hasMinFailures ||
		spec.hasInterval || spec.hasRetries || spec.wantExit != "" ||
		spec.wantOutput != "" || spec.hasOutputMax || spec.outputClean ||
		spec.wantError != "" || spec.wantLastCheck != "" || spec.hasCheckAfter
	if !needsDetail {
		return ""
	}
	if detail == nil {
		return "health-check object missing"
	}
	if spec.wantStatus != "" && detail.Status != spec.wantStatus {
		return "health-check.status=" + detail.Status + " want " + spec.wantStatus
	}
	if spec.hasFailures && detail.ConsecutiveFailures != spec.wantFailures {
		return "consecutive-failures=" + strconv.Itoa(detail.ConsecutiveFailures) + " want " + strconv.Itoa(spec.wantFailures)
	}
	if spec.hasMinFailures && detail.ConsecutiveFailures < spec.wantMinFailures {
		return "consecutive-failures=" + strconv.Itoa(detail.ConsecutiveFailures) + " want >=" + strconv.Itoa(spec.wantMinFailures)
	}
	if spec.hasInterval && detail.Interval != spec.wantInterval {
		return "interval=" + strconv.Itoa(int(detail.Interval)) + " want " + strconv.Itoa(int(spec.wantInterval))
	}
	if spec.hasRetries && detail.Retries != spec.wantRetries {
		return "retries=" + strconv.Itoa(int(detail.Retries)) + " want " + strconv.Itoa(int(spec.wantRetries))
	}
	return matchHealthOutputAndTime(detail, spec)
}

func matchHealthOutputAndTime(detail *healthCheckDetail, spec *healthWaitSpec) string {
	if reason := matchExitStatus(detail.LastExitStatus, spec.wantExit); reason != "" {
		return reason
	}
	if spec.wantOutput != "" && !strings.Contains(detail.LastOutput, spec.wantOutput) {
		return "last-output=" + strconv.Quote(detail.LastOutput) + " missing " + strconv.Quote(spec.wantOutput)
	}
	if spec.hasOutputMax && len(detail.LastOutput) > spec.outputMaxBytes {
		return "len(last-output)=" + strconv.Itoa(len(detail.LastOutput)) + " exceeds " + strconv.Itoa(spec.outputMaxBytes)
	}
	if spec.outputClean && !isCleanOutput(detail.LastOutput) {
		return "last-output contains invalid UTF-8 or control characters: " + strconv.Quote(detail.LastOutput)
	}
	if reason := matchLastError(detail.LastError, spec.wantError); reason != "" {
		return reason
	}
	if spec.wantLastCheck == healthPresentToken && detail.LastCheck == "" {
		return "last-check is absent"
	}
	if spec.wantLastCheck == healthAbsentToken && detail.LastCheck != "" {
		return "last-check=" + detail.LastCheck + " want absent"
	}
	if spec.hasCheckAfter {
		if detail.LastCheck == "" {
			return "last-check is absent"
		}
		ts, err := time.Parse(time.RFC3339Nano, detail.LastCheck)
		if err != nil {
			return "last-check unparseable: " + err.Error()
		}
		if !ts.After(spec.checkAfter) {
			return "last-check=" + detail.LastCheck + " not after " + spec.checkAfter.Format(time.RFC3339Nano)
		}
	}
	return ""
}

func matchExitStatus(got *int, want string) string {
	if want == "" {
		return ""
	}
	if want == healthAbsentToken {
		if got != nil {
			return "last-exit-status=" + strconv.Itoa(*got) + " want absent"
		}
		return ""
	}
	wantNum, err := strconv.Atoi(want)
	if err != nil {
		return "invalid want exit status " + strconv.Quote(want)
	}
	if got == nil {
		return "last-exit-status is absent, want " + want
	}
	if *got != wantNum {
		return "last-exit-status=" + strconv.Itoa(*got) + " want " + want
	}
	return ""
}

func matchLastError(got, want string) string {
	if want == "" {
		return ""
	}
	if want == healthPresentToken {
		if got == "" {
			return "last-error is absent"
		}
		return ""
	}
	if want == healthAbsentToken {
		if got != "" {
			return "last-error=" + strconv.Quote(got) + " want absent"
		}
		return ""
	}
	if !strings.Contains(got, want) {
		return "last-error=" + strconv.Quote(got) + " missing " + strconv.Quote(want)
	}
	return ""
}

func isCleanOutput(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for i := range len(text) {
		ch := text[i]
		if ch == '\t' {
			continue
		}
		if ch < 0x20 {
			return false
		}
		if ch == 0x7f {
			return false
		}
	}
	return true
}

func saveHealthSnapshot(path string, row *healthRow) error {
	lastCheck := ""
	if row.HealthCheck != nil {
		lastCheck = row.HealthCheck.LastCheck
	}
	content := strconv.Itoa(row.ProcessID) + "\t" + row.Since + "\t" + lastCheck + "\n"
	return writeFileAtomic(path, []byte(content), 0o600)
}

func loadHealthSnapshot(path string) (healthSnapshot, error) {
	data, err := os.ReadFile(path) //nolint:gosec // cliio:allow containerprobe reads test snapshot file
	if err != nil {
		return healthSnapshot{}, err
	}
	parts := strings.Split(strings.TrimSuffix(string(data), "\n"), "\t")
	if len(parts) != healthSnapshotParts {
		return healthSnapshot{}, errors.New("malformed snapshot at " + path)
	}
	pid, err := strconv.Atoi(parts[0])
	if err != nil {
		return healthSnapshot{}, errors.New("invalid snapshot pid: " + err.Error())
	}
	return healthSnapshot{
		pid:       pid,
		since:     parts[1],
		lastCheck: parts[2],
	}, nil
}

// runDoctorAbsent polls `show doctor | json` until no finding mentions both
// code and "container <name> ".
func runDoctorAbsent(args []string) int {
	code := args[0]
	name := args[1]
	secs, err := parsePositiveSeconds("doctor-absent", args[2])
	if err != nil {
		fail(err.Error())
	}
	subject := "container " + name + " "
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	var last string
	for {
		answer, cliErr := zeCLI(commandDoctorJSON)
		if cliErr != nil {
			last = cliErr.Error()
		} else {
			last = string(answer)
			if !holdsDoctorFinding(last, code, subject) {
				fmt.Println("probe: doctor finding " + code + " absent for " + name)
				return 0
			}
		}
		if time.Now().After(deadline) {
			fmt.Println("probe: FAIL doctor finding " + code + " still present for " + name + "; last: " + oneLine([]byte(last)))
			return 1
		}
		time.Sleep(doctorStep)
	}
}

func holdsDoctorFinding(body, code, subject string) bool {
	if !strings.Contains(body, code) {
		return false
	}
	return strings.Contains(body, subject)
}

type probeSessionRow struct {
	ID        uint32 `json:"id"`
	Container string `json:"container"`
	User      string `json:"user"`
}

// runSessionCount verifies that `show container session list | json` contains
// exactly wantCount sessions and that every row targets containerName.
func runSessionCount(args []string) int {
	wantCount, err := strconv.Atoi(args[0])
	if err != nil {
		fail("session-count: invalid count " + strconv.Quote(args[0]) + ": " + err.Error())
	}
	if wantCount < 0 {
		fail("session-count: count must be non-negative, got " + args[0])
	}
	containerName := args[1]
	answer, cliErr := zeCLI(commandSessionListJSON)
	if cliErr != nil {
		fmt.Println("probe: FAIL session list error: " + cliErr.Error())
		return 1
	}
	rows, decodeErr := decodeSessionRows(answer)
	if decodeErr != nil {
		fmt.Println("probe: FAIL decode session list: " + decodeErr.Error() + ": " + oneLine(answer))
		return 1
	}
	if len(rows) != wantCount {
		fmt.Println("probe: FAIL session count=" + strconv.Itoa(len(rows)) + " want " + strconv.Itoa(wantCount) + ": " + oneLine(answer))
		return 1
	}
	for _, row := range rows {
		if row.Container != containerName {
			fmt.Println("probe: FAIL session container=" + row.Container + " want " + containerName)
			return 1
		}
	}
	fmt.Println("probe: session count=" + strconv.Itoa(len(rows)) + " container=" + containerName)
	return 0
}

func decodeSessionRows(answer []byte) ([]probeSessionRow, error) {
	var rows []probeSessionRow
	if err := json.Unmarshal(answer, &rows); err != nil {
		var doc struct {
			Sessions []probeSessionRow `json:"sessions"`
		}
		if docErr := json.Unmarshal(answer, &doc); docErr != nil {
			return nil, err
		}
		rows = doc.Sessions
	}
	return rows, nil
}

// runMetricsWait polls an HTTP Prometheus /metrics endpoint until every given
// substring appears in the response body.
func runMetricsWait(args []string) int {
	return pollMetrics(args, "metrics-wait", true)
}

// runMetricsAbsent polls an HTTP Prometheus /metrics endpoint until none of
// the given substrings appear in the response body.
func runMetricsAbsent(args []string) int {
	return pollMetrics(args, "metrics-absent", false)
}

func pollMetrics(args []string, mode string, wantAll bool) int {
	rawURL := args[0]
	secs, err := parsePositiveSeconds(mode, args[1])
	if err != nil {
		fail(err.Error())
	}
	needles := args[2:]
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	client := &http.Client{
		Timeout: healthHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var last string
	for {
		body, fetchErr := fetchMetricsBody(client, rawURL)
		switch {
		case fetchErr != nil:
			last = fetchErr.Error()
		case wantAll:
			missing := firstMissing(body, needles)
			if missing == "" {
				fmt.Println("probe: metrics present at " + rawURL)
				return 0
			}
			last = "missing " + strconv.Quote(missing)
		default:
			found := firstContained(body, needles)
			if found == "" {
				fmt.Println("probe: metrics absent at " + rawURL)
				return 0
			}
			last = "still contains " + strconv.Quote(found)
		}
		if time.Now().After(deadline) {
			fmt.Println("probe: FAIL " + mode + " at " + rawURL + " after " + args[1] + "s; last: " + last)
			return 1
		}
		time.Sleep(doctorStep)
	}
}

func fetchMetricsBody(client *http.Client, rawURL string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), healthHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req) //nolint:gosec // loopback functional test metrics URL
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response body cleanup
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("status " + strconv.Itoa(resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, healthMaxMetricsReadCap))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func firstContained(body string, needles []string) string {
	for _, needle := range needles {
		if strings.Contains(body, needle) {
			return needle
		}
	}
	return ""
}

func firstMissing(body string, needles []string) string {
	for _, needle := range needles {
		if !strings.Contains(body, needle) {
			return needle
		}
	}
	return ""
}
