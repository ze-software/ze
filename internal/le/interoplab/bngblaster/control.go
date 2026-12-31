// Design: docs/architecture/testing/interop.md -- BNG Blaster as a lab peer
// Related: cycle.go -- the only caller
package bngblaster

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	configPath = "/tmp/ze-lab.json"
	socketPath = "/tmp/ze-lab.sock"
	pidPath    = "/tmp/ze-lab.pid"
	logPath    = "/tmp/ze-lab.log"

	// summaryPage is how many lines one session-summary request asks for, so
	// that no answer grows with the size of the run.
	summaryPage = 500

	stateEstablished = "Established"
)

// Lab is the part of a lab this package uses. Both labs' own types meet it.
type Lab interface {
	Exec(context.Context, string, []string, []interoplab.EnvironmentVariable) (interoplab.CommandResult, error)
	ExecDetached(context.Context, string, []string, []interoplab.EnvironmentVariable) error
}

// counters is the part of a session-counters answer the cycle reads.
type counters struct {
	Sessions    int `json:"sessions"`
	Established int `json:"sessions-established"`
	Terminated  int `json:"sessions-terminated"`
	Flapped     int `json:"sessions-flapped"`
}

// line is the part of one session-summary entry the cycle reads.
type line struct {
	ID      int    `json:"session-id"`
	State   string `json:"session-state"`
	Address string `json:"ipv4-address"`
}

// launchScript stores the configuration and becomes BNG Blaster, so the
// stored PID is the program's own. The old socket is removed, because a killed
// program leaves it, and -f passes the interface lock it also leaves.
const launchScript = `printf '%s' "$1" > ` + configPath + ` && rm -f ` + socketPath +
	` && echo $$ > ` + pidPath +
	` && exec bngblaster -b -f -C ` + configPath + ` -S ` + socketPath + ` -l error -l info -l l2tp >> ` + logPath + ` 2>&1`

func launch(ctx context.Context, lab Lab, config []byte) error {
	err := lab.ExecDetached(ctx, PeerName, []string{"sh", "-c", launchScript, "sh", string(config)}, nil)
	if err != nil {
		return fmt.Errorf("start BNG Blaster: %w", err)
	}
	return nil
}

// kill ends BNG Blaster with no goodbye on any line, as a power cut does.
func kill(ctx context.Context, lab Lab) error {
	if _, err := lab.Exec(ctx, PeerName, []string{"sh", "-c", "kill -9 $(cat " + pidPath + ")"}, nil); err != nil {
		return fmt.Errorf("kill BNG Blaster: %w", err)
	}
	return nil
}

// control sends one command and decodes the answer into result. A status other
// than ok is an error: a refused command changed nothing.
func control(ctx context.Context, lab Lab, result any, command ...string) error {
	answer, err := lab.Exec(ctx, PeerName, append([]string{"bngblaster-cli", socketPath}, command...), nil)
	if err != nil {
		return fmt.Errorf("BNG Blaster %s: %w", command[0], err)
	}
	var status struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(answer.Stdout), &status); err != nil {
		return fmt.Errorf("BNG Blaster %s answered no JSON: %.200s", command[0], answer.Stdout)
	}
	if status.Status != "ok" {
		return fmt.Errorf("BNG Blaster refused %s: %s %s", command[0], status.Status, status.Message)
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(answer.Stdout), result); err != nil {
		return fmt.Errorf("decode BNG Blaster %s: %w", command[0], err)
	}
	return nil
}

func readCounters(ctx context.Context, lab Lab) (counters, error) {
	var answer struct {
		Counters *counters `json:"session-counters"`
	}
	if err := control(ctx, lab, &answer, "session-counters"); err != nil {
		return counters{}, err
	}
	if answer.Counters == nil {
		return counters{}, fmt.Errorf("BNG Blaster session-counters answered no counters")
	}
	return *answer.Counters, nil
}

func readLines(ctx context.Context, lab Lab, count int) ([]line, error) {
	lines := make([]line, 0, count)
	for first := 1; first <= count; first += summaryPage {
		last := min(first+summaryPage-1, count)
		var answer struct {
			Lines []line `json:"session-summary"`
		}
		if err := control(ctx, lab, &answer, "session-summary",
			"session-id-min", strconv.Itoa(first), "session-id-max", strconv.Itoa(last)); err != nil {
			return nil, err
		}
		if len(answer.Lines) != last-first+1 {
			return nil, fmt.Errorf("BNG Blaster described %d of the lines %d to %d", len(answer.Lines), first, last)
		}
		lines = append(lines, answer.Lines...)
	}
	return lines, nil
}
