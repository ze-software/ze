// Design: docs/architecture/diagnostics/packet-capture.md -- AF_PACKET live capture

//go:build linux

package cmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/mdlayher/packet"
	"github.com/packetcap/go-pcap/filter"
	"golang.org/x/net/bpf"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const maxPcapBufSize = 64 << 20

// fixShowInterface is the fix of a capture refusal that names another command:
// the interfaces a capture can open.
const fixShowInterface = "show interface"

// capNetRaw is the capability an AF_PACKET socket needs, as capabilities(7)
// spells it and privilege.CapabilityRemedy takes it.
const capNetRaw = "CAP_NET_RAW"

func handleCaptureInterface(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ca, refusal := parseCaptureArgs(validated)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	// The bare capture of this interface: the fix of a refusal the filter, the
	// count or a concurrent capture caused.
	var bare textbuf.Buffer
	bare.Str(cmdCaptureInterface).Byte(' ').Str(ca.iface)
	first, hasFirst, refusal := captureFirstCount(validated.PipeOperations(), bare.String())
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	var problem textbuf.Buffer
	if hasFirst {
		if first > maxCaptureCount {
			var fix, why textbuf.Buffer
			problem.Str(cmdCaptureInterface).Str(": | first ").Int(int64(first)).Str(" is above ").Int(maxCaptureCount)
			why.Str("one capture keeps at most ").Int(maxCaptureCount).Str(" packets")
			fix.Str(bare.String()).Str(" | first ").Int(maxCaptureCount)
			return plugin.OperatorErrorResponse(opererr.New(problem.String(), why.String(), fix.String())), nil
		}
		ca.count = first
	}

	// Resolve the logical interface name to its kernel device via the shared
	// iface resolver (honoring os-name / mac-match), then fetch the *net.Interface
	// the AF_PACKET capture socket needs.
	binding, rerr := iface.Resolve(ca.iface)
	if rerr != nil {
		problem.Str(cmdCaptureInterface).Str(": interface not found: ").Str(ca.iface)
		return plugin.OperatorErrorResponse(opererr.Wrap(rerr, problem.String(),
			"no configured or kernel interface has that name", fixShowInterface)), nil
	}
	ifc, lookupErr := net.InterfaceByName(binding.OsName)
	if lookupErr != nil {
		problem.Str(cmdCaptureInterface).Str(": interface not found: ").Str(ca.iface)
		return plugin.OperatorErrorResponse(opererr.Wrap(lookupErr, problem.String(),
			"the kernel has no device "+binding.OsName+" for that interface", fixShowInterface)), nil
	}

	if _, loaded := activeCaptures.LoadOrStore(ca.iface, true); loaded {
		problem.Str(cmdCaptureInterface).Str(": a capture is already active on ").Str(ca.iface)
		return plugin.OperatorErrorResponse(opererr.New(problem.String(),
			"one capture runs on an interface at a time; run the command again once the running capture ends",
			bare.String())), nil
	}
	defer activeCaptures.Delete(ca.iface)

	var rawInsns []bpf.RawInstruction
	if ca.filter != "" {
		if refusal := validateCaptureFilterNoHostNames(ca.iface, ca.filter); refusal != nil {
			if opErr, ok := errors.AsType[*opererr.Error](refusal); ok {
				return plugin.OperatorErrorResponse(opErr), nil
			}
			return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, nil
		}
		var err error
		rawInsns, err = compileBPF(ca.filter)
		if err != nil {
			var fix textbuf.Buffer
			problem.Str(cmdCaptureInterface).Str(": invalid filter ").Quoted(ca.filter)
			fix.Str(bare.String()).Str(" tcp port 179")
			return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
				"the words after the interface and its options are a pcap filter expression", fix.String())), nil
		}
	}

	conn, err := packet.Listen(ifc, packet.Raw, 0, nil)
	if err != nil {
		problem.Str(cmdCaptureInterface).Str(": cannot open a packet socket on ").Str(ca.iface)
		// Only a refused permission is the missing capability. `show doctor`
		// reports the capability set as information alone, so the fix is the
		// remedy that grants it, worded for how this process was started.
		if errors.Is(err, os.ErrPermission) {
			return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
				"a capture needs the CAP_NET_RAW capability, which this ze process does not hold",
				privilege.CapabilityRemedy(capNetRaw))), nil
		}
		return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
			"the kernel refused a packet socket on that device", fixShowInterface)), nil
	}
	defer func() { _ = conn.Close() }()

	if len(rawInsns) > 0 {
		if setErr := conn.SetBPF(rawInsns); setErr != nil {
			problem.Str(cmdCaptureInterface).Str(": the kernel refused the filter ").Quoted(ca.filter)
			return plugin.OperatorErrorResponse(opererr.Wrap(setErr, problem.String(),
				"the compiled filter could not be attached to the packet socket, so nothing was captured",
				bare.String())), nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), ca.dur)
	defer cancel()

	switch ca.format {
	case captureFormatText:
		return captureText(ctx, conn, ca), nil
	default:
		return capturePcap(ctx, conn, ca)
	}
}

func capturePcap(ctx context.Context, conn *packet.Conn, ca captureArgs) (*plugin.Response, error) {
	var buf bytes.Buffer
	snapLen := uint32(ca.snapLen)
	if err := pcap.WriteFileHeader(&buf, snapLen, linkTypeEthernet); err != nil {
		return nil, fmt.Errorf("capture: pcap header: %w", err)
	}

	rb := make([]byte, maxCaptureSnapLen)
	captured := 0

	for captured < ca.count {
		if ctx.Err() != nil {
			break
		}
		if buf.Len() > maxPcapBufSize {
			break
		}
		deadline, ok := ctx.Deadline()
		if ok {
			if setErr := conn.SetReadDeadline(deadline); setErr != nil {
				break
			}
		}

		n, _, readErr := conn.ReadFrom(rb)
		if readErr != nil {
			break
		}
		if n == 0 {
			continue
		}

		ts := time.Now()
		data := rb[:n]
		if n > ca.snapLen {
			data = rb[:ca.snapLen]
		}
		if err := pcap.WriteRecord(&buf, ts, data, n); err != nil {
			break
		}
		captured++
	}

	return &plugin.Response{ //nolint:nilerr // partial capture returned on ctx deadline/cancel; not a Go error
		Status: plugin.StatusDone,
		Data: plugin.Map{
			captureFormatKey: captureFormatPcap,
			"packets":        captured,
			"pcap":           base64.StdEncoding.EncodeToString(buf.Bytes()),
			"snap-len":       ca.snapLen,
		},
	}, nil
}

func captureText(ctx context.Context, conn *packet.Conn, ca captureArgs) *plugin.Response {
	rb := make([]byte, maxCaptureSnapLen)
	lines := make([]string, 0, min(ca.count, 256))
	captured := 0

	for captured < ca.count {
		if ctx.Err() != nil {
			break
		}
		deadline, ok := ctx.Deadline()
		if ok {
			if setErr := conn.SetReadDeadline(deadline); setErr != nil {
				break
			}
		}

		n, _, readErr := conn.ReadFrom(rb)
		if readErr != nil {
			break
		}
		if n == 0 {
			continue
		}

		ts := time.Now()
		data := rb[:n]
		if n > ca.snapLen {
			data = rb[:ca.snapLen]
		}
		line := formatPacketLine(ts, data)
		lines = append(lines, line)
		captured++
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			captureFormatKey: captureFormatText,
			"packets":        captured,
			"lines":          lines,
		},
	}
}

func compileBPF(expr string) ([]bpf.RawInstruction, error) {
	if err := validateCaptureFilterNoHostNames("", expr); err != nil {
		return nil, err
	}
	parsed := filter.NewExpression(expr)
	f := parsed.Compile()
	insns, err := f.Compile()
	if err != nil {
		return nil, err
	}
	return bpf.Assemble(insns)
}
