// Design: docs/architecture/testing/runner-architecture.md — compiled fixtures reading the BGP peer rows
// Related: misc_fixture_observers.go — dispatchJSON, the decoder these readers share

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The readers of `show bgp peer`, which answers the peer rows themselves: a
// JSON list with one object per configured peer, no wrapper object and no
// speaker figures (docs/architecture/api/commands.md, Design decisions, the
// second 2026-12-14 row). Each row names the configured peer under "name" and
// its IP under "address", and carries every detail field, so no view is
// needed to read a counter. A step that needs the speaker figures (router-id,
// peers-configured) sends bare `show bgp` and reads its "peers" key instead.

// bgpPeerRowsCommand limits peer rows by configured name or by destination
// address. The wildcard covers every address, including peers with no name.
func bgpPeerRowsCommand(selector string) string {
	if selector == "" {
		return cmdShowBGP
	}
	key := fieldName
	if selector == "*" {
		key = "ip"
	} else if _, err := netip.ParseAddr(selector); err == nil {
		key = "ip"
	}
	return cmdShowBGP + " | limit " + key + " " + selector
}

// bgpPeerRowsOf reads a decoded `show bgp peer` answer as its rows. A bare
// `show bgp peer` answers a JSON list of peer row objects. A piped form that
// records pipe metadata (`| limit name` or `| limit ip`) wraps that list as
// `{"data": [...], "pipe": [{"op": ...}]}` because a JSON array has no member
// to carry the pipe metadata (command.injectPipeMeta). Any other shape, or a
// wrapper whose pipe metadata is empty or malformed, is refused, never read as
// no peers.
func bgpPeerRowsOf(value any) ([]map[string]any, error) {
	list, err := bgpPeerRowListOf(value)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(list))
	for index, item := range list {
		row, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("show bgp peer row %d is %T, want an object", index, item)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// bgpPeerRowListOf extracts the raw row slice from either a bare `show bgp peer`
// list or a strict `injectPipeMeta` envelope holding `data` and `pipe` alone.
func bgpPeerRowListOf(value any) ([]any, error) {
	if list, ok := value.([]any); ok {
		return list, nil
	}
	envelope, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("show bgp peer answered %T, want a list of peer rows", value)
	}
	if len(envelope) != 2 {
		return nil, fmt.Errorf("show bgp peer answered an object with %d keys, want a list or a piped data/pipe envelope", len(envelope))
	}
	rawPipe := envelope["pipe"]
	steps, ok := rawPipe.([]any)
	if !ok {
		return nil, fmt.Errorf("show bgp peer envelope has invalid pipe metadata %T", rawPipe)
	}
	if len(steps) == 0 {
		return nil, errors.New("show bgp peer envelope has empty pipe metadata")
	}
	for index, rawStep := range steps {
		step, ok := rawStep.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("show bgp peer pipe step %d is %T, want an object", index, rawStep)
		}
		op, ok := step["op"].(string)
		if !ok {
			return nil, fmt.Errorf("show bgp peer pipe step %d op is %T, want a string", index, step["op"])
		}
		if op == "" {
			return nil, fmt.Errorf("show bgp peer pipe step %d omits op", index)
		}
	}
	rawData := envelope["data"]
	list, ok := rawData.([]any)
	if !ok {
		return nil, fmt.Errorf("show bgp peer envelope data is %T, want a list of peer rows", rawData)
	}
	return list, nil
}

// bgpPeerRowsJSON decodes the raw bytes of a `show bgp peer` answer.
func bgpPeerRowsJSON(raw []byte) ([]map[string]any, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode show bgp peer answer: %w", err)
	}
	return bgpPeerRowsOf(value)
}

// bgpPeerRowsAnswer decodes the raw answer of `show bgp peer`, as
// sdk.Plugin.DispatchCommand returns it, as its rows: the JSON document
// itself, or, on a transport that carried the answer as a JSON string, the
// document inside that string.
func bgpPeerRowsAnswer(raw []byte) ([]map[string]any, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode show bgp peer answer: %w", err)
	}
	if nested, ok := value.(string); ok {
		return bgpPeerRowsJSON([]byte(nested))
	}
	return bgpPeerRowsOf(value)
}

// dispatchBGPPeerRows sends `show bgp peer`, narrowed to selector when it is
// not empty, and answers the rows. A status other than done is an error that
// names it.
func dispatchBGPPeerRows(ctx context.Context, plugin *sdk.Plugin, selector string) ([]map[string]any, error) {
	command := bgpPeerRowsCommand(selector)
	status, value, err := dispatchJSON(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s", command, status)
	}
	rows, err := bgpPeerRowsOf(value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	return rows, nil
}

// bgpPeerRowFor finds the row whose "name" or "address" is key.
func bgpPeerRowFor(rows []map[string]any, key string) (map[string]any, bool) {
	for _, row := range rows {
		if row[fieldAddress] == key {
			return row, true
		}
		if row[fieldName] == key {
			return row, true
		}
	}
	return nil, false
}
