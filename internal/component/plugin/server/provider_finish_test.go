// Design: docs/architecture/api/commands.md -- the finisher a command's owner registers for its providers' answers
// Related: provider_finish.go -- finishProviderAnswer, finishedRecords
// Related: protocol_provider_forward_test.go -- the test provider of show rib these dispatch to

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// markingFinisher is a finisher of the test's own command: it marks a whole
// answer and counts the rows of a streamed one.
type markingFinisher struct{}

func (markingFinisher) FinishDocument(document json.RawMessage) (json.RawMessage, bool) {
	return json.RawMessage(strings.TrimSuffix(string(document), "}") + `,"finished":true}`), true
}

func (markingFinisher) FinishRows(string, []string) (command.ProviderRowsFinisher, bool) {
	return &markingRows{}, true
}

type markingRows struct{ rows int }

func (r *markingRows) Row([]byte) { r.rows++ }

func (r *markingRows) Scalars(stated []rpc.EnvelopeScalar) []rpc.EnvelopeScalar {
	return append(stated, rpc.EnvelopeScalar{Key: "rows-seen", Value: json.RawMessage(strconv.Itoa(r.rows))})
}

// rowsOf yields each document as one row, through the one RawRow a forwarding
// producer refills.
func rowsOf(documents []string) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for _, document := range documents {
			row = append(row[:0], document...)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// answerThroughProvider dispatches a line selecting the test provider, whose
// engine-side hidden command answers resp.
func answerThroughProvider(t *testing.T, resp *plugin.Response, handlerErr error) (*plugin.Response, error) {
	t.Helper()
	d, _ := openForwardCommand(t)
	registerForwardProvider(t, forwardEngineRPC)
	require.NoError(t, d.Register(forwardEngineRPC, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return resp, handlerErr
	}, "the provider's hidden command"))
	return d.Dispatch(operatorContext(), forwardSelection)
}

// TestProviderForwardAppliesRegisteredFinisher registers a finisher for a test
// command and dispatches lines that select its provider on each route.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10, R-10 -- both routes, an engine-side
// hidden RPC and a plugin's hidden command, hand a whole and a streamed answer
// to the finisher the command's owner registered, and a command that registered
// none answers what its provider answered.
// PREVENTS: a route whose answer skips the finisher, and an engine that names
// the command it finishes.
func TestProviderForwardAppliesRegisteredFinisher(t *testing.T) {
	const finished = `{"source":"provider","finished":true}`
	useFinisher := func(t *testing.T) {
		t.Helper()
		t.Cleanup(command.EmptyProviderAnswerFinishersForTest())
		command.RegisterProviderAnswerFinisher(forwardCommand, markingFinisher{})
	}

	t.Run("engine-side RPC, whole", func(t *testing.T) {
		d, _ := openForwardCommand(t)
		useFinisher(t)
		registerForwardProvider(t, forwardEngineRPC)
		registerEngineHidden(t, d, forwardEngineRPC)
		resp, err := d.Dispatch(operatorContext(), forwardSelection)
		require.NoError(t, err)
		assert.JSONEq(t, finished, answerDocument(t, resp))
	})

	t.Run("engine-side RPC, streamed", func(t *testing.T) {
		d, _ := openForwardCommand(t)
		useFinisher(t)
		registerForwardProvider(t, forwardEngineRPC)
		require.NoError(t, d.Register(forwardEngineRPC, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "rows", Rows: rowsOf([]string{`{"n":1}`, `{"n":2}`})}}, nil
		}, "the provider's hidden command"))
		resp, err := d.Dispatch(operatorContext(), forwardSelection)
		require.NoError(t, err)
		assert.JSONEq(t, `{"rows":[{"n":1},{"n":2}],"rows-seen":2}`, answerDocument(t, resp))
	})

	for name, bridged := range map[string]bool{"plugin command in process, whole": true, "plugin command forked, whole": false} {
		t.Run(name, func(t *testing.T) {
			d, _ := openForwardCommand(t)
			useFinisher(t)
			registerForwardProvider(t, forwardPluginRPC)
			servePluginCommand(t, d, forwardPluginRPC, bridged, 1, &forwardTarget{})
			resp, err := d.Dispatch(operatorContext(), forwardSelection)
			require.NoError(t, err)
			assert.JSONEq(t, finished, answerDocument(t, resp))
		})
	}

	t.Run("plugin command, streamed", func(t *testing.T) {
		const count = rpc.AnswerBufferThreshold + 3
		openForwardCommand(t)
		useFinisher(t)
		registerForwardProvider(t, "show cleanup answer")
		s := cleanupAnswerDispatcher(t, rpc.AnswerTail{}, cleanupAnswerRows(count, 1, nil))
		if s.dispatcher.Lookup(forwardCommand) == nil {
			require.NoError(t, s.dispatcher.Register(forwardCommand, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
				return nil, errors.New("the command's own handler answered a provider's line")
			}, "the command's own table"))
		}
		ctx := operatorContext()
		ctx.Server, ctx.RequestContext = s, t.Context()
		resp, err := s.dispatcher.Dispatch(ctx, forwardSelection)
		require.NoError(t, err)
		_, streamed := plugin.RecordRows(resp)
		require.True(t, streamed, "the plugin's walk is forwarded, never collapsed, by the finisher")
		answer, err := plugin.AnswerFor(resp)
		require.NoError(t, err)
		document, err := rpc.CollapseAnswer(answer)
		require.NoError(t, err)
		cleanupAnswerDocument(t, document, count, 1)
		assert.Equal(t, []rpc.EnvelopeScalar{{Key: "rows-seen", Value: json.RawMessage(strconv.Itoa(count))}}, answer.EnvelopeScalars(),
			"a rejected row is not a row of the answer")
	})

	t.Run("a command that registered none", func(t *testing.T) {
		t.Cleanup(command.EmptyProviderAnswerFinishersForTest())
		resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(providerAnswer)}, nil)
		require.NoError(t, err)
		assert.Equal(t, string(providerAnswer), answerDocument(t, resp))
	})
}

// bgpWalk is a received walk of one peer at a time: prefixes rows from peer a,
// every one selected, then the first prefix again from peer b, not selected.
func bgpWalk(prefixes int) []string {
	row := func(n int, peer string, selected bool) string {
		return fmt.Sprintf(`{"prefix":"10.%d.%d.0/24","family":"ipv4/unicast","protocol":"bgp","selected":%t,"attributes":{"peer":%q}}`,
			n/256, n%256, selected, peer)
	}
	rows := make([]string, 0, prefixes+1)
	for n := range prefixes {
		rows = append(rows, row(n, "a", true))
	}
	return append(rows, row(0, "b", false))
}

// TestShowRibFinisherCountsStreamedBGPAnswer streams a BGP answer, on either
// side of the buffering window, to show rib's own finisher, which the system
// RIB this binary links registered.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, C-10, R-9 -- the three counters are
// derived from the rows as they pass, a prefix two peers send is counted once,
// and an answer read part way states none.
// PREVENTS: a streamed show rib bgp with no counter, or with a count of the
// rows a reader happened to take.
func TestShowRibFinisherCountsStreamedBGPAnswer(t *testing.T) {
	for _, prefixes := range []int{2, rpc.AnswerBufferThreshold + 44} {
		t.Run(strconv.Itoa(prefixes), func(t *testing.T) {
			rows := bgpWalk(prefixes)
			resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "routes", Rows: rowsOf(rows)}}, nil)
			require.NoError(t, err)
			answer, err := plugin.AnswerFor(resp)
			require.NoError(t, err)
			document, err := rpc.CollapseAnswer(answer)
			require.NoError(t, err)
			assert.Equal(t, fmt.Sprintf(`{"routes":[%s],"routes-total":%d,"prefixes-total":%d,"routes-selected":%d}`,
				strings.Join(rows, ","), prefixes+1, prefixes, prefixes), string(document))
		})
	}

	t.Run("a reader that stops the walk", func(t *testing.T) {
		resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "routes", Rows: rowsOf(bgpWalk(5))}}, nil)
		require.NoError(t, err)
		records, streamed := plugin.RecordRows(resp)
		require.True(t, streamed)
		for range records.Rows {
			break
		}
		assert.Empty(t, records.Scalars())
	})
}

// TestProviderFinisherStatesNothingOnABrokenWalk breaks a provider's streamed
// answer in each way one can stop short, and reads the finished answer.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10 -- a plugin's answer that broke off
// before its terminator, one whose terminator states a failure, and an
// engine-side walk that fails after its last row each keep their rows and
// state no counter.
// PREVENTS: a count of the rows that did arrive read as the whole answer's.
func TestProviderFinisherStatesNothingOnABrokenWalk(t *testing.T) {
	const count = rpc.AnswerBufferThreshold + 3
	const failure = "evaluation stopped"
	// provider starts a plugin whose command is the test provider's hidden
	// command, under a finisher that counts the rows it sees.
	provider := func(t *testing.T, tail rpc.AnswerTail, rows iter.Seq[rpc.RowRecord]) *Server {
		t.Helper()
		openForwardCommand(t)
		t.Cleanup(command.EmptyProviderAnswerFinishersForTest())
		command.RegisterProviderAnswerFinisher(forwardCommand, markingFinisher{})
		registerForwardProvider(t, "show cleanup answer")
		s := cleanupAnswerDispatcher(t, tail, rows)
		if s.dispatcher.Lookup(forwardCommand) == nil {
			require.NoError(t, s.dispatcher.Register(forwardCommand, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
				return nil, errors.New("the command's own handler answered a provider's line")
			}, "the command's own table"))
		}
		return s
	}
	finished := func(t *testing.T, resp *plugin.Response) string {
		t.Helper()
		answer, err := plugin.AnswerFor(resp)
		require.NoError(t, err)
		document, err := rpc.CollapseAnswer(answer)
		require.NoError(t, err)
		return string(document)
	}

	t.Run("a plugin's answer with no terminator", func(t *testing.T) {
		// The plugin holds its terminator, and the request is canceled once
		// its last row has been read, so the walk ends on no terminator.
		release := make(chan struct{})
		defer close(release)
		s := provider(t, rpc.AnswerTail{}, cleanupAnswerRows(count, 0, func() { <-release }))
		requestCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ctx := operatorContext()
		ctx.Server, ctx.RequestContext = s, requestCtx
		resp, err := s.dispatcher.Dispatch(ctx, forwardSelection)
		require.NoError(t, err)
		records, streamed := plugin.RecordRows(resp)
		require.True(t, streamed)
		walk := records.Rows
		records.Rows = func(yield func(rpc.RowRecord) bool) {
			read := 0
			for row := range walk {
				if !yield(row) {
					return
				}
				read++
				if read == count {
					cancel()
				}
			}
		}
		resp.Data = records
		document := finished(t, resp)
		assert.Contains(t, document, `{"message":"plugin answer ended before its terminator","records":259}`)
		assert.NotContains(t, document, "rows-seen")
	})

	t.Run("a plugin's answer that ends on a failure", func(t *testing.T) {
		s := provider(t, rpc.AnswerTail{Message: failure}, cleanupAnswerRows(count, 0, nil))
		ctx := operatorContext()
		ctx.Server, ctx.RequestContext = s, t.Context()
		resp, err := s.dispatcher.Dispatch(ctx, forwardSelection)
		require.NoError(t, err)
		document := finished(t, resp)
		assert.Equal(t, failure, resp.Error)
		assert.Contains(t, document, `"ordinal":258`)
		assert.NotContains(t, document, "rows-seen")
	})

	t.Run("an engine-side walk that fails after its last row", func(t *testing.T) {
		walk := &plugin.Response{Status: plugin.StatusDone}
		walk.Data = plugin.Records{Key: "routes", Rows: func(yield func(rpc.RowRecord) bool) {
			for row := range rowsOf(bgpWalk(count)) {
				if !yield(row) {
					return
				}
			}
			walk.Error = failure
		}}
		resp, err := answerThroughProvider(t, walk, nil)
		require.NoError(t, err)
		document := finished(t, resp)
		assert.Contains(t, document, `"prefix":"10.0.1.0/24"`)
		assert.NotContains(t, document, "routes-total")
	})

	t.Run("an engine-side walk that sets StatusError with empty Error after its last row", func(t *testing.T) {
		walk := &plugin.Response{Status: plugin.StatusDone}
		walk.Data = plugin.Records{Key: "routes", Rows: func(yield func(rpc.RowRecord) bool) {
			for row := range rowsOf(bgpWalk(count)) {
				if !yield(row) {
					return
				}
			}
			walk.Status = plugin.StatusError
		}}
		resp, err := answerThroughProvider(t, walk, nil)
		require.NoError(t, err)
		document := finished(t, resp)
		assert.Contains(t, document, `"prefix":"10.0.1.0/24"`)
		assert.NotContains(t, document, "routes-total")
	})
}

// TestShowRibFinisherLeavesWholeAnswers hands show rib's finisher the answers
// it has nothing to add to, and the ones whose selection cannot be counted.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, C-10, R-8 -- a whole answer that
// carries its counters passes byte for byte, a producer's own counters
// included; a view that replaces the answer and a failed answer pass
// untouched; rows whose selected is null leave routes-selected null.
// PREVENTS: the finisher rewriting an answer that was already right, or a 0
// where the selection is not known.
func TestShowRibFinisherLeavesWholeAnswers(t *testing.T) {
	const row = `{"prefix":"192.0.2.0/24","family":"ipv4/unicast","protocol":"ospf","selected":true}`
	for name, document := range map[string]string{
		"an OSPF answer":             `{"routes":[` + row + `],"routes-total":1,"prefixes-total":1,"routes-selected":1}`,
		"an IS-IS answer":            `{"routes":[` + row + `],"routes-total":1,"prefixes-total":1,"routes-selected":1,"level-1-routes":1,"level-2-routes":0}`,
		"an empty pre-policy answer": `{"routes":[],"routes-total":0,"prefixes-total":0,"routes-selected":null}`,
		"| count":                    `{"count":3}`,
		"| totals":                   `{"totals":[{"family":"ipv4/unicast","protocol":"ospf","routes-total":1}]}`,
		"a routes key with no list":  `{"routes":3}`,
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(document)}, nil)
			require.NoError(t, err)
			assert.Equal(t, document, answerDocument(t, resp))
		})
	}

	t.Run("a failed answer", func(t *testing.T) {
		failure := errors.New("the provider cannot answer")
		data := plugin.RawJSON(`{"routes":[]}`)
		resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusError, Error: failure.Error(), Data: data}, failure)
		require.ErrorIs(t, err, failure)
		assert.Equal(t, data, resp.Data)
	})

	const unselected = `{"prefix":"192.0.2.0/24","family":"ipv4/unicast","protocol":"bgp","selected":null}`
	const counted = `{"routes":[` + unselected + `],"routes-total":1,"prefixes-total":1,"routes-selected":null}`
	t.Run("a whole view that precedes the selection", func(t *testing.T) {
		resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(`{"routes":[` + unselected + `]}`)}, nil)
		require.NoError(t, err)
		assert.Equal(t, counted, answerDocument(t, resp))
	})
	t.Run("a streamed view that precedes the selection", func(t *testing.T) {
		resp, err := answerThroughProvider(t, &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "routes", Rows: rowsOf([]string{unselected})}}, nil)
		require.NoError(t, err)
		assert.Equal(t, counted, answerDocument(t, resp))
	})
}
