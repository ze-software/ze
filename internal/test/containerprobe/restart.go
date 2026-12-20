// Design: docs/architecture/container/runtime.md -- restart policy, backoff, persistent state
// Related: main.go -- dispatches run-flapping, restarts-ok, and state-check modes
// Related: stages.go -- zeCLI, used by state-check to poll show container list

package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	flappingExitStatus = 3
	// Allow scheduling slack beneath the nominal 1s and 2s exponential backoff
	// delays while still proving backoff grew past the first retry interval.
	backoffGapFirstMin = 800 * time.Millisecond
	backoffGapNextMin  = 1500 * time.Millisecond
	commandListJSON    = "show container list | json"
)

// runFlapping appends its start timestamp (unix nanos) to /starts and exits
// with a failure so restart-policy tests can observe retry counts and backoff.
func runFlapping() int {
	if err := appendLine(startsPath, strconv.AppendInt(nil, time.Now().UnixNano(), 10)); err != nil {
		fmt.Println("probe: FAIL append start timestamp: " + err.Error())
		return 1
	}
	return flappingExitStatus
}

// restartsOK polls /starts in container name's writable layer until at least
// minCount timestamps appear, then checks that timestamps strictly increase
// and that the delay between starts grows (1s -> 2s).
func restartsOK(store, name string, minCount int) bool {
	path := filepath.Join(testStoreUpper(store, name), strings.TrimPrefix(startsPath, "/"))
	var lines []string
	for range recordWaitSteps {
		lines, _ = readLines(path) //nolint:errcheck // absent until the container writes its first start
		if len(lines) >= minCount {
			break
		}
		time.Sleep(recordWaitStep)
	}
	if !judge("the container started at least "+strconv.Itoa(minCount)+" times", len(lines) >= minCount, strconv.Itoa(len(lines))) {
		return false
	}
	stamps := make([]time.Time, 0, len(lines))
	for _, line := range lines {
		ns, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			return judge("every start line is a unix timestamp", false, line)
		}
		stamps = append(stamps, time.Unix(0, ns))
	}
	passed := true
	for i := 1; i < len(stamps); i++ {
		if !stamps[i].After(stamps[i-1]) {
			passed = judge("start timestamps strictly increase", false, lines[i-1]+" -> "+lines[i]) && passed
		}
	}
	if len(stamps) >= 2 {
		gap1 := stamps[1].Sub(stamps[0])
		passed = judge("first retry gap reflects 1s backoff", gap1 >= backoffGapFirstMin, gap1.String()) && passed
	}
	if len(stamps) >= 3 {
		gap2 := stamps[2].Sub(stamps[1])
		passed = judge("second retry gap reflects 2s backoff", gap2 >= backoffGapNextMin, gap2.String()) && passed
	}
	return passed
}

// stateCheckRow mirrors the JSON fields of show container list rows.
type stateCheckRow struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// stateCheck polls show container list | json until container name holds
// wantState and (when wantSubstr is non-empty) its reason contains wantSubstr.
func stateCheck(name, wantState, wantSubstr string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	var last string
	for time.Now().Before(deadline) {
		answer, err := zeCLI(commandListJSON)
		if err != nil {
			last = err.Error()
			time.Sleep(doctorStep)
			continue
		}
		last = string(answer)
		var rows []stateCheckRow
		if err := json.Unmarshal(answer, &rows); err != nil {
			var doc struct {
				Containers []stateCheckRow `json:"containers"`
			}
			if docErr := json.Unmarshal(answer, &doc); docErr != nil {
				time.Sleep(doctorStep)
				continue
			}
			rows = doc.Containers
		}
		for _, row := range rows {
			if row.Name != name {
				continue
			}
			if row.State != wantState {
				break
			}
			if wantSubstr != "" && !strings.Contains(row.Reason, wantSubstr) {
				break
			}
			fmt.Println("probe: " + name + " holds state " + row.State)
			if row.Reason != "" {
				fmt.Println("probe: reason: " + row.Reason)
			}
			return true
		}
		time.Sleep(doctorStep)
	}
	return judge(name+" holds state "+wantState+" with "+strconv.Quote(wantSubstr), false, oneLine([]byte(last)))
}
