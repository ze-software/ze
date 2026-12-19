// Design: docs/architecture/api/process-protocol.md -- "Runtime inspection", the host fallback
// Overview: register_raw_no_inspect.go -- the fixture name this file serves
// Related: runtime_inspect_check_fixture.go -- the step that reads what the daemon answers for this plugin
//
// Every plugin built on the SDK answers runtime-inspect, because Plugin.Run
// starts that worker for it. This plugin is the other kind, one written against
// the documented wire: it dials with the SDK's handshake, then frames each line
// itself and refuses every runtime callback but bye.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	rawNoInspectName = "raw-no-inspect"
	// rawNoInspectMarker is the stderr line the daemon's tail must hold.
	rawNoInspectMarker = "EXT-FALLBACK-MARKER: plugin without runtime-inspect alive"

	rawCallbackPrefix        = "ze-plugin-callback:"
	rawCallbackConfigure     = rawCallbackPrefix + "configure"
	rawCallbackShareRegistry = rawCallbackPrefix + "share-registry"
	rawCallbackBye           = rawCallbackPrefix + "bye"
	rawMethodCapabilities    = "ze-plugin-engine:declare-capabilities"
	rawMethodReady           = "ze-plugin-engine:ready"
	rawVerbOK                = "ok"
)

// rawPluginWire is the plugin's side of one connection, a line at a time. NOT
// safe for concurrent use.
type rawPluginWire struct {
	in  *rpc.FrameReader
	out *rpc.FrameWriter
}

// next reads one line and answers its id, verb and payload.
func (w rawPluginWire) next() (id uint64, verb, payload string, err error) {
	line, err := w.in.Read()
	if err != nil {
		return 0, "", "", err
	}
	id, verb, raw, err := rpc.ParseLine(line)
	if err != nil {
		return 0, "", "", fmt.Errorf("parse the line %q: %w", line, err)
	}
	return id, verb, string(raw), nil
}

// call sends one request and returns once the daemon answered it ok. It
// acknowledges a callback that arrives first.
func (w rawPluginWire) call(id uint64, method string, params json.RawMessage) error {
	if err := w.out.Write(rpc.FormatRequest(id, method, params)); err != nil {
		return fmt.Errorf("send %s: %w", method, err)
	}
	for {
		got, verb, payload, err := w.next()
		if err != nil {
			return fmt.Errorf("wait for the answer of %s: %w", method, err)
		}
		if strings.HasPrefix(verb, rawCallbackPrefix) {
			if err := w.out.Write(rpc.FormatOK(got)); err != nil {
				return fmt.Errorf("acknowledge %s: %w", verb, err)
			}
			continue
		}
		if got != id {
			return fmt.Errorf("%s was request %d, and answer %d came: %s %s", method, id, got, verb, payload)
		}
		if verb != rawVerbOK {
			return fmt.Errorf("the daemon refused %s: %s %s", method, verb, payload)
		}
		return nil
	}
}

// await acknowledges callbacks until method was one of them.
func (w rawPluginWire) await(method string) error {
	for {
		id, verb, payload, err := w.next()
		if err != nil {
			return fmt.Errorf("wait for %s: %w", method, err)
		}
		if !strings.HasPrefix(verb, rawCallbackPrefix) {
			return fmt.Errorf("wait for %s: got %s %s", method, verb, payload)
		}
		if err := w.out.Write(rpc.FormatOK(id)); err != nil {
			return fmt.Errorf("acknowledge %s: %w", verb, err)
		}
		if verb == method {
			return nil
		}
	}
}

// start runs the five startup stages with the declaration given.
func (w rawPluginWire) start(declaration json.RawMessage) error {
	if err := w.call(1, rpc.MethodDeclareRegistration, declaration); err != nil {
		return err
	}
	if err := w.await(rawCallbackConfigure); err != nil {
		return err
	}
	if err := w.call(2, rawMethodCapabilities, json.RawMessage("{}")); err != nil {
		return err
	}
	if err := w.await(rawCallbackShareRegistry); err != nil {
		return err
	}
	return w.call(3, rawMethodReady, json.RawMessage("{}"))
}

// serve refuses every callback as an unknown method, until the daemon says bye
// or closes the connection.
func (w rawPluginWire) serve() error {
	for {
		id, verb, _, err := w.next()
		if rawConnectionEnded(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if verb == rawCallbackBye {
			return w.out.Write(rpc.FormatOK(id))
		}
		if !strings.HasPrefix(verb, rawCallbackPrefix) {
			continue
		}
		refusal := rpc.NewErrorPayload(statusError, "unknown method: "+verb)
		if err := w.out.Write(rpc.FormatError(id, refusal)); err != nil {
			return fmt.Errorf("refuse %s: %w", verb, err)
		}
	}
}

// rawConnectionEnded answers whether a read ended because the connection did,
// which is how a stopped daemon leaves a plugin.
func rawConnectionEnded(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET)
}

// rawNoInspectDriver implements `le test fixture plugin/raw-no-inspect`.
func rawNoInspectDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/raw-no-inspect takes no arguments")
	}
	registration := &sdk.Registration{ProtocolVersion: rpc.ProtocolVersion}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	declaration, err := json.Marshal(registration)
	if err != nil {
		return fmt.Errorf("encode the declaration: %w", err)
	}
	if _, err := os.Stderr.WriteString(rawNoInspectMarker + "\n"); err != nil {
		return fmt.Errorf("write the marker line: %w", err)
	}
	name := env.Get("ze.plugin.name")
	if name == "" {
		name = rawNoInspectName
	}
	conn, err := sdk.DialTLSEnvRaw(name)
	if err != nil {
		return fmt.Errorf("connect %s: %w", name, err)
	}
	defer conn.Close() //nolint:errcheck // the stage or serve result carries the useful error
	stop := context.AfterFunc(ctx, func() {
		conn.Close() //nolint:errcheck,gosec // it only ends the read in progress
	})
	defer stop()
	wire := rawPluginWire{in: rpc.NewFrameReader(conn), out: rpc.NewFrameWriter(conn)}
	if err := wire.start(declaration); err != nil {
		return err
	}
	return wire.serve()
}
