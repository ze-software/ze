// Design: ai/rules/repo-maintenance.md -- self-contained doctor checks owned by
// the plugin that owns the runtime dependency.
// Overview: doctor.go -- registerDoctorChecks, which register.go's init() runs
// Related: health.go -- the health check that dials the same API socket
//
// The two checks here lived in internal/component/doctor and the runner
// reached them by writing their names out. Both fire only under `interface {
// backend vpp }`, which is this backend's trigger, so they are owned here now
// (ai/patterns/registration.md, "Doctor Check Registry") and dropping the
// backend drops them with it:
//
//   - api socket: the backend programs every interface through the VPP API
//     socket, so an unreachable socket is an apply that cannot start. The
//     probe dials the path `vpp { api-socket }` names, or the default the vpp
//     component applies when the leaf is absent.
//   - version: `show_version` over the VPP binary API proves a VPP is running
//     and reports a major.minor version in Ze's supported range (26.06). The
//     check warns rather than errors when unreachable, because an unanswered
//     version request is not evidence about compatibility.

package ifacevpp

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/codec"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeVPPUnreachable names an API socket the backend cannot dial.
// internal/core/diagnostic/codes.go declares it, so `ze show diagnostic` answers.
const codeVPPUnreachable = "doctor-vpp-unreachable"

// codeVPPVersion names a VPP whose version cannot be read, declared beside
// codeVPPUnreachable in the same registry.
const codeVPPVersion = "doctor-vpp-version"

// vppSocketProbeTimeout bounds the API socket dial. It is the timeout the
// doctor runner used before the check moved, and it is not shortened by the
// functional-test probe override because a unix socket answers or refuses at
// once.
const vppSocketProbeTimeout = 5 * time.Second

const (
	vppShowVersionProgramSize   = 32
	vppShowVersionStringSize    = 32
	vppShowVersionBuildDateSize = 32
	vppShowVersionBuildDirSize  = 256
	vppShowVersionReplySize     = 4 + vppShowVersionProgramSize + vppShowVersionStringSize + vppShowVersionBuildDateSize + vppShowVersionBuildDirSize

	fixVPPVersionCheck = "ze show diagnostic " + codeVPPVersion
	fixVPPUnreachable  = "ze show vpp"
)

// vppShowVersionRequest is the narrow hand-maintained VPP core request
// (`vpp/api/vpe.api`, show_version CRC 0x51077d14). Registered in register.go.
type vppShowVersionRequest struct{}

func (m *vppShowVersionRequest) Reset()                        { *m = vppShowVersionRequest{} }
func (*vppShowVersionRequest) GetMessageName() string          { return "show_version" }
func (*vppShowVersionRequest) GetCrcString() string            { return "51077d14" }
func (*vppShowVersionRequest) GetMessageType() api.MessageType { return api.RequestMessage }
func (*vppShowVersionRequest) Size() int                       { return 0 }
func (*vppShowVersionRequest) Marshal(b []byte) ([]byte, error) {
	if b == nil {
		return []byte{}, nil
	}
	return b[:0], nil
}
func (*vppShowVersionRequest) Unmarshal([]byte) error { return nil }

// vppShowVersionReply is the narrow hand-maintained VPP core reply
// (`vpp/api/vpe.api`, show_version_reply CRC 0xc919bde1). Registered in register.go.
type vppShowVersionReply struct {
	Retval         int32
	Program        string
	Version        string
	BuildDate      string
	BuildDirectory string
}

func (m *vppShowVersionReply) Reset()                        { *m = vppShowVersionReply{} }
func (*vppShowVersionReply) GetMessageName() string          { return "show_version_reply" }
func (*vppShowVersionReply) GetCrcString() string            { return "c919bde1" }
func (*vppShowVersionReply) GetMessageType() api.MessageType { return api.ReplyMessage }
func (*vppShowVersionReply) Size() int                       { return vppShowVersionReplySize }
func (m *vppShowVersionReply) Marshal(b []byte) ([]byte, error) {
	if b == nil {
		b = make([]byte, vppShowVersionReplySize)
	}
	if len(b) < vppShowVersionReplySize {
		return nil, io.ErrShortBuffer
	}
	buf := codec.NewBuffer(b)
	buf.EncodeInt32(m.Retval)
	buf.EncodeString(m.Program, vppShowVersionProgramSize)
	buf.EncodeString(m.Version, vppShowVersionStringSize)
	buf.EncodeString(m.BuildDate, vppShowVersionBuildDateSize)
	buf.EncodeString(m.BuildDirectory, vppShowVersionBuildDirSize)
	return buf.Bytes(), nil
}
func (m *vppShowVersionReply) Unmarshal(b []byte) error {
	if len(b) < vppShowVersionReplySize {
		return io.ErrUnexpectedEOF
	}
	buf := codec.NewBuffer(b)
	m.Retval = buf.DecodeInt32()
	m.Program = buf.DecodeString(vppShowVersionProgramSize)
	m.Version = buf.DecodeString(vppShowVersionStringSize)
	m.BuildDate = buf.DecodeString(vppShowVersionBuildDateSize)
	m.BuildDirectory = buf.DecodeString(vppShowVersionBuildDirSize)
	return nil
}

// vppAPISocketDial is the probe checkVPPAPISocket runs: it opens the API socket
// and hands the connection back for the check to close, so a socket that
// accepts and then fails to close is told apart from one that refuses. It is
// NIL on every platform VPP does not run on, for the reason lcpPluginProbe is:
// the skip is then a property of the value, not of a branch no test can reach.
// A var so the unit tests drive every answer on any platform; every test that
// calls checkVPPAPISocket MUST set it and MUST restore it.
var vppAPISocketDial = defaultVPPAPISocketDial()

// vppVersionProbe reads the running VPP's version over the configured binary
// API socket, nil off Linux, under the same rule as vppAPISocketDial.
var vppVersionProbe = defaultVPPVersionProbe()

// defaultVPPAPISocketDial returns the socket dial for this platform, and nil
// where VPP does not run.
func defaultVPPAPISocketDial() func(context.Context, string) (io.Closer, error) {
	if runtime.GOOS != goosLinux {
		return nil
	}
	return dialVPPAPISocket
}

// defaultVPPVersionProbe returns the version probe for this platform, and nil
// where VPP does not run.
func defaultVPPVersionProbe() func(context.Context, string) (string, error) {
	if runtime.GOOS != goosLinux {
		return nil
	}
	return vppShowVersionAPI
}

// dialVPPAPISocket connects to the VPP API socket.
func dialVPPAPISocket(ctx context.Context, path string) (io.Closer, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", path)
}

// openVPPAPIChannel connects to sockPath and opens one binary API channel.
// Caller MUST close both channel and connector.
func openVPPAPIChannel(ctx context.Context, sockPath string) (*vppcomp.Connector, api.Channel, error) {
	connector := vppcomp.NewConnector(sockPath)
	if err := connector.Connect(ctx, 1, time.Second); err != nil {
		return nil, nil, err
	}
	channel, err := connector.NewChannel()
	if err != nil {
		connector.Close()
		return nil, nil, err
	}
	return connector, channel, nil
}

// vppShowVersionAPI queries VPP's version through the VPP binary API socket.
func vppShowVersionAPI(ctx context.Context, sockPath string) (string, error) {
	connector, channel, err := openVPPAPIChannel(ctx, sockPath)
	if err != nil {
		return "", err
	}
	defer connector.Close()
	defer channel.Close()
	var reply vppShowVersionReply
	if err := channel.SendRequest(&vppShowVersionRequest{}).ReceiveReply(&reply); err != nil {
		return "", err
	}
	if reply.Retval != 0 {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("show_version failed: retval ").Int(int64(reply.Retval)).String())
	}
	return reply.Version, nil
}

// vppAPISocketPath returns the configured `vpp { api-socket }` or vppSocketPath.
func vppAPISocketPath(tree *config.Tree) string {
	sockPath := ""
	if vpp := tree.GetContainer(backendVPP); vpp != nil {
		sockPath, _ = vpp.Get("api-socket")
	}
	if sockPath == "" {
		return vppSocketPath
	}
	return sockPath
}

// vppBackendConfigured reports whether the config selects this backend. A nil
// tree is the missing-config phase, which neither check runs in, and a context
// carrying anything else is a runner defect the runner's own type assertion
// reports (doctorTree, internal/component/doctor/registry.go).
func vppBackendConfigured(ctx diagnostic.DoctorCheckContext) (*config.Tree, bool) {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil, false
	}
	ifaceTree := tree.GetContainer("interface")
	if ifaceTree == nil {
		return nil, false
	}
	backend, _ := ifaceTree.Get("backend")
	if backend != backendVPP {
		return nil, false
	}
	return tree, true
}

// checkVPPAPISocket reports an API socket the backend cannot dial. A refused
// dial is an error, because no interface can be programmed; a connection that
// opened and failed to close is a warning.
func checkVPPAPISocket(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := vppBackendConfigured(ctx)
	if !ok {
		return nil
	}
	if vppAPISocketDial == nil {
		return nil
	}
	sockPath := vppAPISocketPath(tree)

	probeCtx, cancel := context.WithTimeout(context.Background(), vppSocketProbeTimeout)
	defer cancel()
	var tb textbuf.Buffer
	conn, err := vppAPISocketDial(probeCtx, sockPath)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeVPPUnreachable,
			Fix:      fixVPPUnreachable,
			Severity: diagnostic.SeverityError,
			Message:  tb.Str("VPP API socket unreachable: ").Str(sockPath).Str(": ").Err(err).String(),
			Path:     sockPath,
		}}
	}
	if closeErr := conn.Close(); closeErr != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeVPPUnreachable,
			Fix:      fixVPPUnreachable,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("VPP API socket close: ").Str(sockPath).Str(": ").Err(closeErr).String(),
			Path:     sockPath,
		}}
	}
	return nil
}

// parseVPPMajorMinor extracts major and minor release numbers from a VPP
// show_version string (such as "26.06-release" or "vpp v26.06-rc0~1").
func parseVPPMajorMinor(raw string) (major, minor int, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "vpp ")
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if cut := strings.IndexAny(s, "- \t\r\n"); cut >= 0 {
		s = s[:cut]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}
	if maj < 0 {
		return 0, 0, false
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, false
	}
	if min < 0 {
		return 0, 0, false
	}
	return maj, min, true
}

func vppVersionSupported(major, minor int) bool {
	wantMajor, wantMinor, pinnedOK := parseVPPMajorMinor(vppcomp.PinnedVPPVersion)
	if !pinnedOK {
		panic("BUG: invalid PinnedVPPVersion " + vppcomp.PinnedVPPVersion)
	}
	if major != wantMajor {
		return false
	}
	return minor == wantMinor
}

// checkVPPVersion queries VPP's version over the configured VPP binary API
// socket and warns when unreachable, unparseable, or outside the supported
// range (26.06).
func checkVPPVersion(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := vppBackendConfigured(ctx)
	// refuse-by-default: guards vppDoctorChecks -- off the VPP interface backend or with a nil config tree this check does not apply
	if !ok {
		return nil
	}
	// refuse-by-default: guards vppDoctorChecks -- vppVersionProbe is nil off Linux where VPP does not run
	if vppVersionProbe == nil {
		return nil
	}

	sockPath := vppAPISocketPath(tree)
	probeCtx, cancel := context.WithTimeout(context.Background(), vppProbeTimeout)
	defer cancel()
	out, err := vppVersionProbe(probeCtx, sockPath)
	var tb textbuf.Buffer
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeVPPVersion,
			Fix:      fixVPPVersionCheck,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("cannot determine VPP version on ").Str(sockPath).Str(": ").Err(err).String(),
		}}
	}
	version := strings.TrimSpace(out)
	major, minor, parsed := parseVPPMajorMinor(version)
	if !parsed {
		return []diagnostic.Diagnostic{{
			Code:     codeVPPVersion,
			Fix:      fixVPPVersionCheck,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("unexpected VPP version output: ").Str(version).String(),
		}}
	}
	if !vppVersionSupported(major, minor) {
		return []diagnostic.Diagnostic{{
			Code:     codeVPPVersion,
			Fix:      fixVPPVersionCheck,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("unsupported VPP version ").Quoted(version).
				Str(" (supported: ").Str(vppcomp.PinnedVPPVersion).
				Str("); run Ze's bundled VPP ").Str(vppcomp.PinnedVPPVersion).
				Str(" or see ").Str(fixVPPVersionCheck).String(),
		}}
	}
	return nil
}
