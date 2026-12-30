// Design: docs/architecture/api/ipc_protocol.md -- ze-cli bounded codec and limit tests.
// Related: codec.go -- FrameReader, DecodeFrame, EncodeFrame, OperErrToPayload, PayloadToOperErr.

package protocol

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/version"
)

type stubBackend struct {
	helloFn    func(context.Context, HelloRequest) (HelloResponse, error)
	schemaFn   func(context.Context, SchemaGetRequest) (SchemaGetResponse, error)
	execFn     func(context.Context, CmdExecRequest) (CmdExecResponse, error)
	completeFn func(context.Context, CmdCompleteRequest) (CmdCompleteResponse, error)
	historyFn  func(context.Context, CmdHistoryRequest) (CmdHistoryResponse, error)
	editor     EditorController
	streams    StreamOpener
}

func (b *stubBackend) Hello(ctx context.Context, req HelloRequest) (HelloResponse, error) {
	if b.helloFn != nil {
		return b.helloFn(ctx, req)
	}
	return HelloResponse{ProtocolVersion: ProtocolVersion, User: "operator", SchemaHash: "abc"}, nil
}

func (b *stubBackend) SchemaGet(ctx context.Context, req SchemaGetRequest) (SchemaGetResponse, error) {
	if b.schemaFn != nil {
		return b.schemaFn(ctx, req)
	}
	return SchemaGetResponse{SchemaHash: "abc"}, nil
}

func (b *stubBackend) ExecCommand(ctx context.Context, req CmdExecRequest) (CmdExecResponse, error) {
	if b.execFn != nil {
		return b.execFn(ctx, req)
	}
	return CmdExecResponse{Status: "done"}, nil
}

func (b *stubBackend) Complete(ctx context.Context, req CmdCompleteRequest) (CmdCompleteResponse, error) {
	if b.completeFn != nil {
		return b.completeFn(ctx, req)
	}
	return CmdCompleteResponse{}, nil
}

func (b *stubBackend) History(ctx context.Context, req CmdHistoryRequest) (CmdHistoryResponse, error) {
	if b.historyFn != nil {
		return b.historyFn(ctx, req)
	}
	return CmdHistoryResponse{}, nil
}

func (b *stubBackend) Editor() EditorController {
	return b.editor
}

func (b *stubBackend) Streams() StreamOpener {
	return b.streams
}

func gzipBase64JSON(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	env := CompressedEnvelope{
		Encoding: CompressionGzipBase64,
		Data:     base64.StdEncoding.EncodeToString(buf.Bytes()),
	}
	out, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return out
}

// VALIDATES: AC-6 -- bounded #<id> and !<sid> line framing, exact 65536 vs
// 65537 control limit, 4 MiB frame limit, 1024 B gzip threshold, gzip bomb
// fail-closed at 4 MiB + 1, malformed line rejection, and bad protocol-version
// 3-part opererr response.
// PREVENTS: unbounded line/decompression allocation, off-by-one boundary leaks,
// or silent acceptance of corrupt frames and mismatched protocol versions.
func TestCodecFramingAndLimits(t *testing.T) {
	t.Run("round_trip_all_frame_kinds", func(t *testing.T) {
		frames := []Frame{
			{Kind: FrameKindRequest, ID: 1, Verb: MethodHello, Payload: json.RawMessage(`{"protocol-version":1}`)},
			{Kind: FrameKindOK, ID: 1, Payload: json.RawMessage(`{"user":"admin"}`)},
			{Kind: FrameKindOK, ID: 2},
			{Kind: FrameKindError, ID: 3, Payload: json.RawMessage(`{"problem":"bad","why":"invalid","fix":"ze ssh"}`)},
			{Kind: FrameKindPush, ID: 7, Verb: PushEventData, Payload: json.RawMessage(`{"sid":7,"seq":1,"payload":{"ok":true}}`)},
			{Kind: FrameKindPush, ID: 7, Verb: PushEventEnd, Payload: json.RawMessage(`{"sid":7,"reason":"closed"}`)},
		}
		for _, want := range frames {
			wire, err := EncodeFrame(want, false, MaxFrameBytes)
			if err != nil {
				t.Fatalf("EncodeFrame(%+v): %v", want, err)
			}
			got, err := DecodeFrame(wire, MaxFrameBytes)
			if err != nil {
				t.Fatalf("DecodeFrame(%q): %v", wire, err)
			}
			if got.Kind != want.Kind || got.ID != want.ID {
				t.Fatalf("frame mismatch: got (%v, %d), want (%v, %d)", got.Kind, got.ID, want.Kind, want.ID)
			}
			if string(got.Payload) != string(want.Payload) {
				t.Fatalf("payload mismatch: got %s, want %s", got.Payload, want.Payload)
			}
		}
	})

	t.Run("control_line_exact_65536_vs_65537_boundary", func(t *testing.T) {
		prefix := `#42 cmd.exec {"line":"`
		suffix := `"}`
		exactFill := MaxControlBytes - len(prefix) - len(suffix)
		validLine := []byte(prefix + strings.Repeat("a", exactFill) + suffix)
		if len(validLine) != MaxControlBytes {
			t.Fatalf("test setup line length = %d, want %d", len(validLine), MaxControlBytes)
		}

		frValid := NewFrameReader(bytes.NewReader(append(slicesClone(validLine), '\n')), MaxControlBytes)
		got, err := frValid.ReadFrame()
		if err != nil {
			t.Fatalf("ReadFrame at exact %d bytes failed: %v", MaxControlBytes, err)
		}
		if got.ID != 42 || got.Verb != MethodCmdExec {
			t.Fatalf("unexpected decoded frame: %+v", got)
		}

		tooLongLine := []byte(prefix + strings.Repeat("a", exactFill+1) + suffix)
		if len(tooLongLine) != MaxControlBytes+1 {
			t.Fatalf("test setup oversized length = %d, want %d", len(tooLongLine), MaxControlBytes+1)
		}

		if _, err := DecodeFrame(tooLongLine, MaxControlBytes); !errors.Is(err, ErrControlTooLarge) {
			t.Fatalf("DecodeFrame at %d bytes = %v, want ErrControlTooLarge", len(tooLongLine), err)
		}

		frOversized := NewFrameReader(bytes.NewReader(append(tooLongLine, '\n')), MaxControlBytes)
		if _, err := frOversized.ReadFrame(); !errors.Is(err, ErrControlTooLarge) {
			t.Fatalf("ReadFrame at %d bytes = %v, want ErrControlTooLarge", MaxControlBytes+1, err)
		}
	})

	t.Run("frame_limit_4MiB_exact_boundary", func(t *testing.T) {
		prefix := `#9 ok {"data":"`
		suffix := `"}`
		exactFill := MaxFrameBytes - len(prefix) - len(suffix)
		validLine := []byte(prefix + strings.Repeat("b", exactFill) + suffix)
		if len(validLine) != MaxFrameBytes {
			t.Fatalf("setup length = %d, want %d", len(validLine), MaxFrameBytes)
		}
		if _, err := DecodeFrame(validLine, MaxFrameBytes); err != nil {
			t.Fatalf("DecodeFrame at %d bytes failed: %v", MaxFrameBytes, err)
		}

		overLine := []byte(prefix + strings.Repeat("b", exactFill+1) + suffix)
		if _, err := DecodeFrame(overLine, MaxFrameBytes); !errors.Is(err, ErrFrameTooLarge) {
			t.Fatalf("DecodeFrame at %d bytes = %v, want ErrFrameTooLarge", MaxFrameBytes+1, err)
		}
	})

	t.Run("gzip_threshold_1023_vs_1024_bytes", func(t *testing.T) {
		prefix := `{"v":"`
		suffix := `"}`

		belowPayload := json.RawMessage(prefix + strings.Repeat("x", CompressThreshold-1-len(prefix)-len(suffix)) + suffix)
		if len(belowPayload) != CompressThreshold-1 {
			t.Fatalf("below payload len = %d, want %d", len(belowPayload), CompressThreshold-1)
		}
		wireBelow, err := EncodeFrame(Frame{Kind: FrameKindOK, ID: 1, Payload: belowPayload}, true, MaxFrameBytes)
		if err != nil {
			t.Fatalf("EncodeFrame below threshold: %v", err)
		}
		if bytes.Contains(wireBelow, []byte(CompressionGzipBase64)) {
			t.Fatalf("payload of %d bytes should not be gzipped", len(belowPayload))
		}

		atPayload := json.RawMessage(prefix + strings.Repeat("x", CompressThreshold-len(prefix)-len(suffix)) + suffix)
		if len(atPayload) != CompressThreshold {
			t.Fatalf("at payload len = %d, want %d", len(atPayload), CompressThreshold)
		}
		wireAt, err := EncodeFrame(Frame{Kind: FrameKindOK, ID: 2, Payload: atPayload}, true, MaxFrameBytes)
		if err != nil {
			t.Fatalf("EncodeFrame at threshold: %v", err)
		}
		if !bytes.Contains(wireAt, []byte(CompressionGzipBase64)) {
			t.Fatalf("payload of %d bytes must use %s wrapper", len(atPayload), CompressionGzipBase64)
		}

		decoded, err := DecodeFrame(wireAt, MaxFrameBytes)
		if err != nil {
			t.Fatalf("DecodeFrame gzipped: %v", err)
		}
		if string(decoded.Payload) != string(atPayload) {
			t.Fatalf("decompressed payload mismatch: got len %d, want len %d", len(decoded.Payload), len(atPayload))
		}
	})

	t.Run("gzip_bomb_fails_closed_at_4MiB_plus_1", func(t *testing.T) {
		prefix := `{"blob":"`
		suffix := `"}`

		exactFill := MaxDecompressedBytes - len(prefix) - len(suffix)
		exactJSON := []byte(prefix + strings.Repeat("z", exactFill) + suffix)
		if len(exactJSON) != MaxDecompressedBytes {
			t.Fatalf("exactJSON len = %d, want %d", len(exactJSON), MaxDecompressedBytes)
		}
		exactLine := append([]byte("#5 ok "), gzipBase64JSON(t, exactJSON)...)
		if _, err := DecodeFrame(exactLine, MaxFrameBytes); err != nil {
			t.Fatalf("DecodeFrame at %d decompressed bytes failed: %v", MaxDecompressedBytes, err)
		}

		bombJSON := []byte(prefix + strings.Repeat("z", exactFill+1) + suffix)
		bombLine := append([]byte("#5 ok "), gzipBase64JSON(t, bombJSON)...)
		if _, err := DecodeFrame(bombLine, MaxFrameBytes); !errors.Is(err, ErrDecompressedTooLarge) {
			t.Fatalf("DecodeFrame gzip bomb = %v, want ErrDecompressedTooLarge", err)
		}
	})

	t.Run("malformed_frames_fail_closed", func(t *testing.T) {
		badLines := [][]byte{
			[]byte(""),
			[]byte("ping {}"),
			[]byte("# "),
			[]byte("#abc ping {}"),
			[]byte("#18446744073709551616 ping {}"),
			[]byte("#1"),
			[]byte("#1 ping "),
			[]byte("#1 ok\r"),
			[]byte("#1 ok []"),
			[]byte(`#1 ok {"broken":`),
			[]byte(`#1 ok {"encoding":"brotli","data":"AAAA"}`),
			[]byte(`#1 ok {"encoding":"gzip+base64","data":"!!!not-base64!!!"}`),
			[]byte(`!1 unknown {"sid":1}`),
		}
		for _, line := range badLines {
			if _, err := DecodeFrame(line, MaxFrameBytes); err == nil {
				t.Fatalf("DecodeFrame(%q) unexpectedly succeeded", line)
			}
		}
	})

	t.Run("bad_protocol_version_returns_three_part_opererr", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvErrCh := make(chan error, 1)
		go func() {
			srvErrCh <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvErrCh; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		_, err = cli.Hello(t.Context(), HelloRequest{ProtocolVersion: 99, ClientVersion: "99.01.10"})
		if err == nil {
			t.Fatal("Hello with protocol-version 99 succeeded, want error")
		}
		var oe *opererr.Error
		if !errors.As(err, &oe) {
			t.Fatalf("Hello error = %T (%v), want *opererr.Error", err, err)
		}
		if oe.Problem() == "" || oe.Why() == "" || oe.Fix() == "" {
			t.Fatalf("incomplete opererr: problem=%q why=%q fix=%q", oe.Problem(), oe.Why(), oe.Fix())
		}
		rel := version.Release()
		if !strings.Contains(oe.Problem(), rel) {
			t.Fatalf("opererr problem = %q, want release %q", oe.Problem(), rel)
		}
		if !strings.Contains(oe.Problem(), "v99") {
			t.Fatalf("opererr problem = %q, want v99", oe.Problem())
		}
		if !strings.Contains(oe.Problem(), "v1") {
			t.Fatalf("opererr problem = %q, want v1", oe.Problem())
		}
		if !strings.Contains(oe.Why(), "99.01.10") {
			t.Fatalf("opererr why = %q, want client version 99.01.10", oe.Why())
		}
		if !strings.Contains(oe.Why(), rel) {
			t.Fatalf("opererr why = %q, want release %q", oe.Why(), rel)
		}
		if !strings.Contains(oe.Fix(), rel) {
			t.Fatalf("opererr fix = %q, want release %q", oe.Fix(), rel)
		}
		if !strings.Contains(oe.Fix(), "ze ssh") {
			t.Fatalf("opererr fix = %q, want ze ssh", oe.Fix())
		}
	})

	t.Run("oversized_control_line_returns_error_and_closes_cleanly", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvErrCh := make(chan error, 1)
		go func() {
			srvErrCh <- srv.Run(ctx)
		}()

		oversized := "#12 cmd.exec {\"line\":\"" + strings.Repeat("q", MaxControlBytes) + "\"}\n"
		if _, err := io.WriteString(clientConn, oversized); err != nil {
			t.Fatalf("write oversized request: %v", err)
		}

		fr := NewFrameReader(clientConn, MaxFrameBytes)
		resp, err := fr.ReadFrame()
		if err != nil {
			t.Fatalf("read error response after oversized control line: %v", err)
		}
		if resp.Kind != FrameKindError || resp.ID != 12 {
			t.Fatalf("got frame (%v, %d), want (FrameKindError, 12)", resp.Kind, resp.ID)
		}
		_ = clientConn.Close()

		srvErr := <-srvErrCh
		if !errors.Is(srvErr, ErrControlTooLarge) {
			t.Fatalf("ServerSession.Run error = %v, want ErrControlTooLarge", srvErr)
		}
	})
}

func slicesClone(in []byte) []byte {
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

// VALIDATES: AC-6 -- DecodeFrame handles arbitrary malformed, truncated, or
// compressed frames without panicking or allocating past MaxDecompressedBytes.
// PREVENTS: peer-controlled socket input crashing the daemon or client.
func FuzzDecodeFrame(f *testing.F) {
	f.Add([]byte(`#1 hello {"protocol-version":1}`))
	f.Add([]byte(`#2 ok {"user":"admin"}`))
	f.Add([]byte(`#3 error {"problem":"p","why":"w","fix":"ze ssh"}`))
	f.Add([]byte(`!1 data {"sid":1,"seq":1,"payload":{}}`))
	f.Add([]byte(`!1 end {"sid":1,"reason":"closed"}`))
	f.Add([]byte(`#4 ok {"encoding":"gzip+base64","data":"H4sIAAAAAAAA/6tWKkktLlGyUlAqS8wpTtVRKi1OLULRSq0FAKKG6W4eAAAA"}`))
	f.Add([]byte(`#0`))
	f.Add([]byte(`bad`))

	f.Fuzz(func(t *testing.T, data []byte) {
		frame, err := DecodeFrame(data, MaxFrameBytes)
		if err != nil {
			return
		}
		if frame.Kind == FrameKindUnspecified {
			t.Fatalf("DecodeFrame returned FrameKindUnspecified with nil error")
		}
	})
}
