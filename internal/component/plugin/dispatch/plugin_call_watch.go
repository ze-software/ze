// Design: docs/architecture/api/commands.md -- a forwarded plugin command whose caller left is counted until the plugin answers
// Related: invocation_watch.go -- InvocationWatch, which these calls report to
// Related: command.go -- routeToProcessWithEvents and DispatchSubsystem, the two routes that forward a command
// Related: command_answer.go -- documentPluginResponse, which reads a document answer

package dispatch

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// answerEnd is how a plugin's answer ended. It MUST be read after the range
// over the answer's records returned, on the goroutine that ranged. *rpc.Answer
// states it for a call with no watch, and *watchedAnswer for a watched one.
type answerEnd interface {
	Err() error
	Message() string
	EnvelopeScalars() []rpc.EnvelopeScalar
	RecordAnswerMetadata() (*rpc.ExecuteCommandRecordAnswer, error)
}

// callPlugin makes one forwarded plugin command. ctx is how long the caller
// waits: it ends when the limit the plugin declared passes, or with the context
// around it. Its cause says which. cmdName and opID name the call in the record
// of a panic. send MUST make the call under the context it is given.
//
// With no watch on ctx the call runs under ctx itself. With one it runs under a
// context that no cancellation ends (watchedAnswer), and the caller still stops
// waiting when ctx ends.
//
// The caller MUST end ctx once it has read the answer or stopped reading it.
func callPlugin(ctx context.Context, cmdName, opID string, send func(context.Context) (*rpc.Answer, error)) (*rpc.Answer, answerEnd, error) {
	watch := invocationWatchOf(ctx)
	if watch == nil {
		answer, err := send(ctx)
		if err != nil {
			return nil, nil, err
		}
		return answer, answer, nil
	}
	// A caller that already left sends nothing, as without a watch: the call
	// itself runs under a context that does not say so.
	if err := ctx.Err(); err != nil {
		watch.noteExpiry(ctx)
		return nil, nil, err
	}
	w := &watchedAnswer{
		ctx:     ctx,
		watch:   watch,
		cmdName: cmdName,
		opID:    opID,
		ended:   watch.begin(),
		opened:  make(chan struct{}),
		openErr: errPluginCallDefect,
		records: make(chan rpc.Record),
	}
	go w.read(send)
	return w.open()
}

// watchedAnswer is one forwarded plugin command that an InvocationWatch counts.
//
// One goroutine (read) stays with the call for its whole life. It hands each
// record to the caller while the caller waits, discards the rest once ctx
// ended, and reports the real end when the plugin's answer or its connection
// ended, or the connection gave up on the answer. That end is its only stop, so there is one goroutine for each call the
// plugin has not answered. open, rows and the answerEnd methods run on the
// caller's own goroutine.
type watchedAnswer struct {
	// ctx is the caller's wait. Its end is what makes read discard. It is held
	// rather than passed because rpc.Answer.Records states no context
	// parameter, and the rows are read after the call that got ctx returned.
	// callPlugin's doc states who ends it.
	ctx     context.Context //nolint:containedctx // rpc.Answer.Records has no ctx parameter; see callPlugin
	watch   *InvocationWatch
	cmdName string
	opID    string
	ended   func() // reports the real end of the call to watch

	// opened is closed once the call answered or failed. answer and openErr
	// are written before that and never after. openErr starts as the defect,
	// so a read that ends early never looks like an answer.
	opened  chan struct{}
	answer  *rpc.Answer
	openErr error

	// records carries the rows one at a time and is closed at the end of the
	// answer. discarded and broken are written before that close: a row was
	// thrown away, or read ended before the answer did.
	records   chan rpc.Record
	discarded bool
	broken    error

	// complete and cut belong to the caller's goroutine: the range saw the end
	// of the answer, or ctx ended first.
	complete bool
	cut      error
}

// read makes the call and stays with it until the plugin is done.
func (w *watchedAnswer) read(send func(context.Context) (*rpc.Answer, error)) {
	defer w.finish()
	defer commandPanics().handler.Contain(
		func() taskguard.Context { return commandUnit(w.cmdName, w.opID) }, nil)

	answer, err := send(context.WithoutCancel(w.ctx))
	if err != nil {
		w.openErr = err
		return
	}
	w.answer, w.openErr = answer, nil
	w.broken = errPluginCallDefect
	close(w.opened)
	// Bounded by the answer: the plugin's terminator, the end of its connection,
	// or a connection that gave up on the answer (InvocationWatch) ends the
	// range.
	for record := range answer.Records {
		if w.discarded {
			continue
		}
		select {
		case w.records <- record:
		case <-w.ctx.Done():
			w.discarded = true
		}
	}
	w.broken = nil
}

// finish reports the real end before the caller can see it, so that a caller
// which read the whole answer finds the call no longer counted.
func (w *watchedAnswer) finish() {
	w.ended()
	if w.openErr != nil {
		close(w.opened)
	}
	close(w.records)
}

// open waits for the call to be answered, for as long as the caller waits.
func (w *watchedAnswer) open() (*rpc.Answer, answerEnd, error) {
	select {
	case <-w.opened:
	case <-w.ctx.Done():
		select {
		case <-w.opened: // both are ready: the plugin did answer
		default:
			w.watch.noteExpiry(w.ctx)
			return nil, nil, w.ctx.Err()
		}
	}
	if w.openErr != nil {
		return nil, nil, w.openErr
	}
	return &rpc.Answer{Type: w.answer.Type, Key: w.answer.Key, Fields: w.answer.Fields, Records: w.rows}, w, nil
}

// rows yields the records read hands over, until the answer or ctx ends.
func (w *watchedAnswer) rows(yield func(rpc.Record) bool) {
	for {
		record, more := w.next()
		if !more {
			return
		}
		if !yield(record) {
			return
		}
	}
}

func (w *watchedAnswer) next() (rpc.Record, bool) {
	select {
	case record, more := <-w.records:
		return w.take(record, more)
	case <-w.ctx.Done():
	}
	select {
	case record, more := <-w.records: // both are ready: the plugin did answer
		return w.take(record, more)
	default:
		w.cutOff()
		return rpc.Record{}, false
	}
}

func (w *watchedAnswer) take(record rpc.Record, more bool) (rpc.Record, bool) {
	if more {
		return record, true
	}
	if w.discarded {
		w.cutOff()
		return rpc.Record{}, false
	}
	w.complete = true
	return rpc.Record{}, false
}

// cutOff records that ctx ended before the answer did.
func (w *watchedAnswer) cutOff() {
	w.cut = w.ctx.Err()
	w.watch.noteExpiry(w.ctx)
}

// Err answers why the answer stopped before its terminator, as rpc.Answer.Err
// does: nil when it arrived, and nil when the caller stopped the range itself.
func (w *watchedAnswer) Err() error {
	if w.cut != nil {
		return w.cut
	}
	if !w.complete {
		return nil
	}
	if w.broken != nil {
		return w.broken
	}
	return w.answer.Err()
}

// Message answers the terminator's text, and "" when none arrived.
func (w *watchedAnswer) Message() string {
	if !w.complete {
		return ""
	}
	return w.answer.Message()
}

// EnvelopeScalars answers the terminator's scalars, and none when none arrived.
func (w *watchedAnswer) EnvelopeScalars() []rpc.EnvelopeScalar {
	if !w.complete {
		return nil
	}
	return w.answer.EnvelopeScalars()
}

// RecordAnswerMetadata answers a copy of the terminator, and refuses an answer
// whose terminator did not arrive.
func (w *watchedAnswer) RecordAnswerMetadata() (*rpc.ExecuteCommandRecordAnswer, error) {
	if !w.complete {
		return nil, errors.New("command answer has no completed terminator")
	}
	return w.answer.RecordAnswerMetadata()
}

// callSubsystem hands one command to a forked subsystem. It has no limit of its
// own, so ctx alone ends the caller's wait. With a watch on ctx the call runs
// under a context that no cancellation ends, and is counted until the subsystem
// answered or its connection ended.
func callSubsystem(ctx context.Context, cmdName, opID string, handle func(context.Context) (*plugin.Response, error)) (*plugin.Response, error) {
	watch := invocationWatchOf(ctx)
	if watch == nil {
		return handle(ctx)
	}
	if err := ctx.Err(); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	call := &watchedSubsystemCall{
		cmdName: cmdName,
		opID:    opID,
		ended:   watch.begin(),
		done:    make(chan handlerCallResult, 1),
	}
	go call.run(context.WithoutCancel(ctx), handle)
	select {
	case result := <-call.done:
		return result.resp, result.err
	case <-ctx.Done():
	}
	select {
	case result := <-call.done: // both are ready: the subsystem did answer
		return result.resp, result.err
	default:
		err := ctx.Err()
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
}

// watchedSubsystemCall is one subsystem command that an InvocationWatch counts.
// Its goroutine lives as long as the call, and its result goes to a channel
// with room for it, so a caller that left never holds it.
type watchedSubsystemCall struct {
	cmdName string
	opID    string
	ended   func()
	done    chan handlerCallResult
}

func (c *watchedSubsystemCall) run(ctx context.Context, handle func(context.Context) (*plugin.Response, error)) {
	result := handlerCallResult{err: errHandlerNoAnswer}
	defer func() {
		c.ended()
		c.done <- result
	}()
	defer commandPanics().handler.Contain(
		func() taskguard.Context { return commandUnit(c.cmdName, c.opID) },
		func(p *taskguard.Panic) {
			result = handlerCallResult{resp: plugin.OperatorErrorResponse(handlerPanicRefusal(c.cmdName, c.opID, p))}
		},
	)
	resp, err := handle(ctx)
	result = handlerCallResult{resp: resp, err: err}
}
