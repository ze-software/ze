// Design: docs/functional-tests.md -- the show rib checks, one ndjson shape at every answer size
// Related: register_show_rib_ndjson_shape.go -- the registration of this check
// Related: show_rib_answer.go -- the single `ze cli` runs it judges

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	showRIBNDJSONEmpty  = "show rib bgp | limit exact 198.51.100.0/24 | ndjson"
	showRIBNDJSONSmall  = "show rib bgp | limit longer 10.10.0.0/22 | ndjson"
	showRIBNDJSONWhole  = "show rib bgp | ndjson"
	showRIBNDJSONFirst  = "show rib bgp | first 5 | ndjson"
	showRIBNDJSONSorted = "show rib bgp | limit longer 10.10.0.0/22 | sort prefix | ndjson"
	showRIBNDJSONCount  = "show rib bgp | ndjson | count"
	showRIBNDJSONLast   = "show rib bgp | limit longer 10.10.0.0/22 | ndjson | last 1"

	// showRIBNDJSONSmallRows is how many of the peer's /24 routes 10.10.0.0/22
	// covers, under the 256 rows at which an answer starts to stream.
	showRIBNDJSONSmallRows = 4
	// showRIBNDJSONWholeRows is how many routes the peer sends, over those 256.
	showRIBNDJSONWholeRows = 260
	showRIBNDJSONFirstRows = 5
)

// ndjsonRows is what the route lines of one ndjson answer hold.
type ndjsonRows struct {
	// prefixes is the prefix of each line, in answer order.
	prefixes []string
	// keys is the sorted key set every line shares; nil for zero lines.
	keys []string
}

// showRIBNDJSONShape implements `le test fixture plugin/show-rib-ndjson-shape`.
// It requires one shape of `show rib bgp | ndjson` at zero, 4 and 260 rows and
// under a sort: one route object a line, all with the same keys, then one line
// of counters. It also requires the single document of `| first 5 | ndjson`,
// and that a line transform after `| ndjson` never reads the counters line.
func showRIBNDJSONShape(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: plugin/show-rib-ndjson-shape")
	}
	checkCtx, cancel := showRIBCheckContext(ctx)
	defer cancel()

	if _, err := readNDJSONRows(checkCtx, showRIBNDJSONEmpty, 0); err != nil {
		return err
	}
	small, err := readNDJSONRows(checkCtx, showRIBNDJSONSmall, showRIBNDJSONSmallRows)
	if err != nil {
		return err
	}
	whole, err := readNDJSONRows(checkCtx, showRIBNDJSONWhole, showRIBNDJSONWholeRows)
	if err != nil {
		return err
	}
	if !slices.Equal(small.keys, whole.keys) {
		return fmt.Errorf("the row keys differ between the small answer %q and the streamed one %q", small.keys, whole.keys)
	}
	if err := showRIBCheck(checkCtx, showRIBNDJSONFirst, judgeNDJSONFirst); err != nil {
		return err
	}
	sorted, err := readNDJSONRows(checkCtx, showRIBNDJSONSorted, showRIBNDJSONSmallRows)
	if err != nil {
		return err
	}
	if !slices.IsSorted(sorted.prefixes) {
		return fmt.Errorf("`%s` answered prefixes out of order: %q", showRIBNDJSONSorted, sorted.prefixes)
	}
	if !slices.Equal(sorted.keys, small.keys) {
		return fmt.Errorf("the row keys differ between the sorted answer %q and the unsorted one %q", sorted.keys, small.keys)
	}
	if err := showRIBCheck(checkCtx, showRIBNDJSONCount, judgeNDJSONCount); err != nil {
		return err
	}
	if err := showRIBCheck(checkCtx, showRIBNDJSONLast, judgeNDJSONLast); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: show rib bgp | ndjson emitted one shape across 0, 4, 5, sorted, and 260 rows\n").StdOut()
}

// readNDJSONRows runs command once and requires want route lines and the
// counters line after them.
func readNDJSONRows(ctx context.Context, command string, want int) (ndjsonRows, error) {
	var rows ndjsonRows
	err := showRIBCheck(ctx, command, func(answer string) error {
		var err error
		rows, err = judgeNDJSONRows(answer, want)
		return err
	})
	return rows, err
}

// judgeNDJSONRows reads an answer of want route lines and one counters line.
func judgeNDJSONRows(answer string, want int) (ndjsonRows, error) {
	lines := answerLines(answer)
	if len(lines) != want+1 {
		return ndjsonRows{}, fmt.Errorf("got %d lines, want %d", len(lines), want+1)
	}
	var rows ndjsonRows
	for index, line := range lines[:want] {
		var row map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return ndjsonRows{}, fmt.Errorf("decode line %d: %w", index, err)
		}
		prefix, err := judgeNDJSONRow(row)
		if err != nil {
			return ndjsonRows{}, fmt.Errorf("line %d %s: %w", index, line, err)
		}
		keys := slices.Sorted(maps.Keys(row))
		if index == 0 {
			rows.keys = keys
		}
		if !slices.Equal(keys, rows.keys) {
			return ndjsonRows{}, fmt.Errorf("line %d has the keys %q, and line 0 has %q", index, keys, rows.keys)
		}
		rows.prefixes = append(rows.prefixes, prefix)
	}
	if err := judgeNDJSONCounters(lines[want], want); err != nil {
		return ndjsonRows{}, err
	}
	return rows, nil
}

// judgeNDJSONRow requires a selected BGP route object, not an envelope that
// wraps routes, and answers its prefix.
func judgeNDJSONRow(row map[string]json.RawMessage) (string, error) {
	if _, wrapped := row[envelopeKeyRoutes]; wrapped {
		return "", errors.New("is an envelope that wraps routes, not a route")
	}
	if string(row["protocol"]) != `"bgp"` {
		return "", errors.New("is not a route of protocol bgp")
	}
	if string(row["selected"]) != valueTrue {
		return "", errors.New("is not selected")
	}
	raw, held := row[columnPrefix]
	if !held {
		return "", errors.New("has no prefix")
	}
	var prefix string
	if err := json.Unmarshal(raw, &prefix); err != nil {
		return "", fmt.Errorf("decode the prefix: %w", err)
	}
	return prefix, nil
}

// judgeNDJSONCounters requires the last line to hold the three counters, each
// equal to want, and nothing else.
func judgeNDJSONCounters(line string, want int) error {
	var counters map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &counters); err != nil {
		return fmt.Errorf("decode the counters line: %w", err)
	}
	keys := []string{showRIBKeyPrefixesTotal, showRIBKeyRoutesSelected, showRIBKeyRoutesTotal}
	if held := slices.Sorted(maps.Keys(counters)); !slices.Equal(held, keys) {
		return fmt.Errorf("the last line holds %q, want the counters %q alone", held, keys)
	}
	for _, key := range keys {
		if string(counters[key]) != strconv.Itoa(want) {
			return fmt.Errorf("the counters line has %s %s, want %d", key, counters[key], want)
		}
	}
	return nil
}

// judgeNDJSONFirst requires the one document `| first 5 | ndjson` answers: the
// row selection folds its `pipe` metadata into the envelope, which then stays
// one line.
func judgeNDJSONFirst(answer string) error {
	lines := answerLines(answer)
	if len(lines) != 1 {
		return fmt.Errorf("got %d lines, want one document", len(lines))
	}
	var document struct {
		Pipe        json.RawMessage   `json:"pipe"`
		Routes      []json.RawMessage `json:"routes"`
		RoutesTotal *int              `json:"routes-total"`
	}
	if err := decodeShowRIBAnswer(lines[0], &document); err != nil {
		return err
	}
	if len(document.Pipe) == 0 {
		return errors.New("the document has no pipe metadata")
	}
	if len(document.Routes) != showRIBNDJSONFirstRows {
		return fmt.Errorf("the document holds %d routes, want %d", len(document.Routes), showRIBNDJSONFirstRows)
	}
	if !holdsValue(document.RoutesTotal, showRIBNDJSONFirstRows) {
		return fmt.Errorf("routes-total is not %d", showRIBNDJSONFirstRows)
	}
	return nil
}

// judgeNDJSONCount requires a count of the route lines alone.
func judgeNDJSONCount(answer string) error {
	var document struct {
		Count *int `json:"count"`
	}
	if err := decodeShowRIBAnswer(answer, &document); err != nil {
		return err
	}
	if !holdsValue(document.Count, showRIBNDJSONWholeRows) {
		return fmt.Errorf("count is not %d, the number of route lines", showRIBNDJSONWholeRows)
	}
	return nil
}

// judgeNDJSONLast requires the last route line, never the counters line.
func judgeNDJSONLast(answer string) error {
	lines := answerLines(answer)
	if len(lines) != 1 {
		return fmt.Errorf("got %d lines, want 1", len(lines))
	}
	var row map[string]json.RawMessage
	if err := decodeShowRIBAnswer(lines[0], &row); err != nil {
		return err
	}
	if _, counters := row[showRIBKeyRoutesTotal]; counters {
		return errors.New("the last line is the counters line, not a route")
	}
	if _, held := row[columnPrefix]; !held {
		return errors.New("the last line has no prefix")
	}
	return nil
}

// answerLines answers the lines of an answer that hold more than white space.
func answerLines(answer string) []string {
	var lines []string
	for line := range strings.SplitSeq(answer, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
