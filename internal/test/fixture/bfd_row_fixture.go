// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: daemon_await_answer_fixture.go -- the barrier this one follows
// Related: register_bfd.go -- the name a .ci calls it by

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// bfdRow is the part of a row of `show bfd` that this barrier compares.
type bfdRow struct {
	Peer       string `json:"peer"`
	Instance   string `json:"network-instance"`
	State      string `json:"state"`
	LocalDiscr uint32 `json:"local-discriminator"`
	TxPackets  uint64 `json:"tx-packets"`
	RxPackets  uint64 `json:"rx-packets"`
}

// errBFDRowUsage is the answer to arguments it cannot read.
var errBFDRowUsage = errors.New("usage: daemon/bfd-row save|quiet|kept <peer[@instance]> <file>, sent <peer[@instance]> <file> <packets>, or distinct <peerA[@instance]> <peerB[@instance]>")

// daemonBFDRow compares the row of one session with the row it saved before. A session
// that keeps its discriminator and its counters is the same session, which the state alone
// does not say.
//
//   - save writes the row to file.
//   - sent waits until the session has sent that many packets more than the saved row.
//   - quiet refuses a session that has sent a packet since the saved row.
//   - kept waits until the session is up, has the discriminator of the saved row, and
//     has received two packets more than at the start of the wait.
//   - distinct asserts that two sessions carry distinct non-zero local discriminators.
func daemonBFDRow(ctx context.Context, args []string) error {
	if len(args) < 3 {
		return errBFDRowUsage
	}
	action, peer, file := args[0], args[1], args[2]
	waitCtx, cancel := context.WithTimeout(ctx, WaitBudget(50, 30*time.Second))
	defer cancel()
	if action == "distinct" {
		if len(args) != 3 {
			return errBFDRowUsage
		}
		if err := checkBFDDistinctDiscriminators(waitCtx, peer, file); err != nil {
			return err
		}
		fmt.Println("OK: bfd-row " + strings.Join(args, " "))
		return nil
	}
	now, err := readBFDRow(waitCtx, peer)
	if err != nil {
		return err
	}
	if action == "save" {
		return saveBFDRow(file, now)
	}
	saved, err := loadBFDRow(file)
	if err != nil {
		return err
	}
	switch action {
	case "quiet":
		if now.TxPackets != saved.TxPackets {
			return fmt.Errorf("the session to %s has sent %d packets, want %d as in the saved row", peer, now.TxPackets, saved.TxPackets)
		}
	case directionSent:
		if len(args) != 4 {
			return errBFDRowUsage
		}
		packets, parseErr := strconv.ParseUint(args[3], 10, 32)
		if parseErr != nil {
			return errors.Join(errBFDRowUsage, parseErr)
		}
		err = awaitBFDRow(waitCtx, peer, func(row bfdRow) bool { return row.TxPackets >= saved.TxPackets+packets })
	case "kept":
		if now.LocalDiscr != saved.LocalDiscr {
			return fmt.Errorf("the session to %s has local discriminator %d, want %d as before", peer, now.LocalDiscr, saved.LocalDiscr)
		}
		err = awaitBFDRow(waitCtx, peer, func(row bfdRow) bool {
			return row.State == bfdSilentShownUp && row.LocalDiscr == saved.LocalDiscr && row.RxPackets >= now.RxPackets+2
		})
	default:
		return errBFDRowUsage
	}
	if err != nil {
		return err
	}
	fmt.Println("OK: bfd-row " + strings.Join(args, " "))
	return nil
}

// awaitBFDRow reads the row of peer until done accepts it.
func awaitBFDRow(ctx context.Context, peer string, done func(bfdRow) bool) error {
	var row bfdRow
	var failure error
	reached := Poll(ctx, WaitAttempts(50, awaitAnswerDelay, 120), awaitAnswerDelay, func() bool {
		read, err := readBFDRow(ctx, peer)
		if err != nil {
			failure = err
			return false
		}
		row, failure = read, nil
		return done(row)
	})
	if reached {
		return nil
	}
	return errors.Join(fmt.Errorf("the session to %s did not get there: %+v", peer, row), failure)
}

// readBFDRow answers the one row of peer.
func readBFDRow(ctx context.Context, peer string) (bfdRow, error) {
	code, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "cli", "-c", "show bfd | json compact")
	if err != nil {
		return bfdRow{}, fmt.Errorf("run show bfd: %w", err)
	}
	if code != 0 {
		return bfdRow{}, fmt.Errorf("show bfd exited %d: %s", code, awaitAnswerTail(stderr))
	}
	return findBFDRow(stdout, peer)
}

// checkBFDDistinctDiscriminators reads show bfd once and refuses if either
// selector is missing or the two sessions share a zero or identical local
// discriminator.
func checkBFDDistinctDiscriminators(ctx context.Context, first, second string) error {
	code, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "cli", "-c", "show bfd | json compact")
	if err != nil {
		return fmt.Errorf("run show bfd: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("show bfd exited %d: %s", code, awaitAnswerTail(stderr))
	}
	return requireDistinctBFDDiscriminators(stdout, first, second)
}

func requireDistinctBFDDiscriminators(answer, first, second string) error {
	rowA, err := findBFDRow(answer, first)
	if err != nil {
		return err
	}
	rowB, err := findBFDRow(answer, second)
	if err != nil {
		return err
	}
	if rowA.LocalDiscr == 0 {
		return fmt.Errorf("zero local discriminator for %s", first)
	}
	if rowB.LocalDiscr == 0 {
		return fmt.Errorf("zero local discriminator for %s", second)
	}
	if rowA.LocalDiscr == rowB.LocalDiscr {
		return fmt.Errorf("%s and %s share local discriminator %d", first, second, rowA.LocalDiscr)
	}
	return nil
}

// findBFDRow answers the one row matching selector (`<peer>` or
// `<peer>@<network-instance>`) in an answer of `show bfd`. None, or two, is an
// error.
func findBFDRow(answer, selector string) (bfdRow, error) {
	var rows []bfdRow
	if err := json.Unmarshal([]byte(answer), &rows); err != nil {
		return bfdRow{}, fmt.Errorf("decode show bfd: %w; answer: %s", err, awaitAnswerTail(answer))
	}
	peer, instance, hasInstance := strings.Cut(selector, "@")
	var found []bfdRow
	for _, row := range rows {
		if row.Peer != peer {
			continue
		}
		if hasInstance && row.Instance != instance {
			continue
		}
		found = append(found, row)
	}
	if len(found) != 1 {
		return bfdRow{}, fmt.Errorf("show bfd has %d rows of %s, want 1: %s", len(found), selector, awaitAnswerTail(answer))
	}
	return found[0], nil
}

func saveBFDRow(file string, row bfdRow) error {
	text, err := json.Marshal(row)
	if err != nil {
		return fmt.Errorf("encode the row: %w", err)
	}
	if err := os.WriteFile(file, text, 0o600); err != nil {
		return fmt.Errorf("save the row: %w", err)
	}
	return nil
}

func loadBFDRow(file string) (bfdRow, error) {
	text, err := os.ReadFile(file) //nolint:gosec // the .ci names a file of its own directory
	if err != nil {
		return bfdRow{}, fmt.Errorf("read the saved row: %w", err)
	}
	var row bfdRow
	if err := json.Unmarshal(text, &row); err != nil {
		return bfdRow{}, fmt.Errorf("decode the saved row: %w", err)
	}
	return row, nil
}
