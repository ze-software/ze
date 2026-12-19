// Design: docs/architecture/bgp/filter-irr.md -- what one verdict costs as sessions are added
package filter_irr

import (
	"encoding/binary"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// benchListEntries is the length of every AS-SET list, the same whatever
	// the session count, so that count is the only thing that varies.
	benchListEntries = 256
	// benchGroup is the group every session is a member of, so a filter that
	// reads the session's group has one to read.
	benchGroup = "transit"
)

// benchSession is one configured BGP session with a remote AS number, an
// AS-SET and a prefix list no other session has.
type benchSession struct {
	name     string
	address  string
	asn      uint32
	asSet    string
	prefixes []string
}

func newBenchSession(index int) benchSession {
	number := strconv.Itoa(index)
	s := benchSession{
		name:     "session-" + number,
		address:  netip.AddrFrom4([4]byte{172, 16, byte(index >> 8), byte(index)}).String(),
		asn:      65001 + uint32(index),
		asSet:    "AS-BENCH-" + number,
		prefixes: make([]string, benchListEntries),
	}
	// One /28 in every 32 addresses of 10.0.0.0/8: 1000 lists of 256 fit, no
	// two overlap, and no two entries are adjacent.
	for entry := range s.prefixes {
		var address [4]byte
		binary.BigEndian.PutUint32(address[:], 10<<24+uint32(index*benchListEntries+entry)*32)
		s.prefixes[entry] = netip.PrefixFrom(netip.AddrFrom4(address), 28).String()
	}
	return s
}

// announced is the prefix the session announces: the middle entry of its own
// list, because the evaluator walks a list from its start.
func (s *benchSession) announced() string {
	return s.prefixes[benchListEntries/2]
}

// benchReference is the ONE place that states how a session reaches the
// filter. Change it, and nothing else in this file, when the reference form or
// the declared reads change: figures taken before and after are then those of
// one benchmark (AC-28).
//
//   - chain is the session's import chain entry.
//   - filter is the filter name the engine puts in each call.
//   - fields holds the reads filterDecls declares, in the engine's shape. It
//     MUST hold each declared read the route carries, and no other.
//
// The session selects the list: chain names the plugin alone, which runs its
// filter named default, and fields holds the session's name and group beside
// the announced prefix. The UPDATE withdraws nothing, so the engine leaves
// withdrawn out of the object.
func benchReference(s *benchSession) (chain, filter string, fields []byte) {
	return pluginName, filterDefault, withSession(s.name, benchGroup, announceFields(s.announced()))
}

// route is the session's UPDATE as the evaluator receives it.
func (s *benchSession) route() sdk.FilterRoute {
	_, filter, fields := benchReference(s)
	return rpc.InputFilterRoute(&sdk.FilterUpdateInput{
		Filter: filter, Direction: "import", Peer: s.address, PeerAS: s.asn, Fields: fields,
	})
}

// config is the session's entry in its group's peer list. It enables Route
// Refresh because configure warns about every enrolled peer that does not.
func (s *benchSession) config() map[string]any {
	chain, _, _ := benchReference(s)
	return map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": s.address}},
		"session": map[string]any{
			"asn":        map[string]any{"remote": strconv.FormatUint(uint64(s.asn), 10)},
			"irr":        map[string]any{"as-set": s.asSet},
			"capability": map[string]any{"route-refresh": "enable"},
		},
		"filter": map[string]any{"import": map[string]any{
			"filters": []any{chain}, "final": "accept",
		}},
	}
}

// benchPlugin configures count sessions and reads their stored lists. The
// readmitter is there because every verdict asks it whether anything is held;
// its worker is not started, so nothing runs beside the measured calls.
func benchPlugin(b *testing.B, count int) (*irrPlugin, []benchSession) {
	b.Helper()
	state := newFakeConsumerState()
	sessions := make([]benchSession, count)
	peers := make(map[string]any, count)
	for i := range sessions {
		sessions[i] = newBenchSession(i)
		session := &sessions[i]
		state.storeList(b, session.asSet, strings.Join(session.prefixes, " "))
		peers[session.name] = session.config()
	}
	plug := storedPlugin(state, nil)
	plug.readmit = newReadmitter(newFakeReadmitEngine(), plug, time.Hour)
	plug.configureOf(map[string]any{"group": map[string]any{benchGroup: map[string]any{"peer": peers}}})
	readStored(plug)
	return plug, sessions
}

// BenchmarkEvaluate measures one verdict of the plugin's evaluator: an IPv4
// unicast UPDATE announcing one prefix its session's list holds, with no prefix
// held for re-admission. The two session counts show whether a verdict costs
// more as sessions are added.
//
// Every session is judged once before the timed loop, and only its own list
// holds the prefix it announces, so a run whose lists were not all loaded fails
// instead of timing a reject. The loop then repeats one session's UPDATE.
//
// VALIDATES: AC-28, the evaluator's time and allocations per UPDATE.
func BenchmarkEvaluate(b *testing.B) {
	for _, count := range []int{1, 1000} {
		b.Run("sessions="+strconv.Itoa(count), func(b *testing.B) {
			// An accepted UPDATE logs at Info, which is off by default. Turned
			// on, the benchmark would time the terminal.
			if logger().Enabled(b.Context(), slog.LevelInfo) {
				b.Fatal("the filter logs at Info, so every verdict would be printed: unset the ze.log variables and run again")
			}
			plug, sessions := benchPlugin(b, count)
			for i := range sessions {
				route := sessions[i].route()
				out, err := plug.evaluate(&route)
				if err != nil {
					b.Fatalf("%s: %v", sessions[i].name, err)
				}
				if out.Action != sdk.FilterAccept {
					b.Fatalf("%s announcing %s = %v, want accept by its own list",
						sessions[i].name, sessions[i].announced(), out.Action)
				}
			}
			if held := plug.readmit.heldCount(); held != 0 {
				b.Fatalf("%d prefixes held, want none", held)
			}
			// Both counts time the same session, so the UPDATE, its prefix text and
			// its list are equal and only the number of sessions differs.
			route := sessions[0].route()
			b.ReportAllocs()
			for b.Loop() {
				out, err := plug.evaluate(&route)
				if err != nil {
					b.Fatal(err)
				}
				if out.Action != sdk.FilterAccept {
					b.Fatalf("verdict = %v, want accept", out.Action)
				}
			}
		})
	}
}
