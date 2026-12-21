// Design: docs/architecture/ai-assistant.md -- SSH session AI forwarding metadata and reverse channel dialer
// Detail: session.go -- parseSessionRequest (separate so malformed ZE_AI_* never blocks SSH login)
// Detail: ssh.go -- SessionRequest and teaHandler wire AIForward, DialAI, and AIWarning

package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// AIForwardMeta carries validated, non-secret AI forwarding hints extracted
// from an interactive SSH session's RFC 4254 env requests.
type AIForwardMeta struct {
	Enabled  bool
	Provider string
	Model    string
}

// parseSessionAIForward parses ZE_AI_FORWARD, ZE_AI_PROVIDER, and ZE_AI_MODEL
// from environ separately from parseSessionRequest so malformed or unsupported
// AI metadata disables AI forwarding with a warning instead of refusing login.
func parseSessionAIForward(environ []string) (AIForwardMeta, string) {
	var (
		forwardSeen  bool
		providerSeen bool
		modelSeen    bool
		forwardVal   string
		providerVal  string
		modelVal     string
	)
	for _, entry := range environ {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		switch key {
		case sshclient.EnvAIForward:
			if forwardSeen {
				return AIForwardMeta{}, aiDisabledWarning("duplicate " + sshclient.EnvAIForward + " environment entry")
			}
			forwardSeen = true
			forwardVal = value
		case sshclient.EnvAIProvider:
			if providerSeen {
				return AIForwardMeta{}, aiDisabledWarning("duplicate " + sshclient.EnvAIProvider + " environment entry")
			}
			providerSeen = true
			providerVal = value
		case sshclient.EnvAIModel:
			if modelSeen {
				return AIForwardMeta{}, aiDisabledWarning("duplicate " + sshclient.EnvAIModel + " environment entry")
			}
			modelSeen = true
			modelVal = value
		}
	}

	if !forwardSeen && !providerSeen && !modelSeen {
		return AIForwardMeta{}, ""
	}
	if !forwardSeen {
		return AIForwardMeta{}, aiDisabledWarning("missing " + sshclient.EnvAIForward)
	}
	if forwardVal != sshclient.AIForwardEnabled {
		var tb textbuf.Buffer
		return AIForwardMeta{}, aiDisabledWarning(
			tb.Str("invalid ").Str(sshclient.EnvAIForward).Byte('=').Quoted(forwardVal).Str(" (expected ").Quoted(sshclient.AIForwardEnabled).Byte(')').String(),
		)
	}
	if !providerSeen {
		return AIForwardMeta{}, aiDisabledWarning("missing " + sshclient.EnvAIProvider)
	}
	if !sshclient.IsSupportedAIProvider(providerVal) {
		var tb textbuf.Buffer
		return AIForwardMeta{}, aiDisabledWarning(
			tb.Str("unsupported ").Str(sshclient.EnvAIProvider).Byte('=').Quoted(providerVal).Str(" (supported: ").
				Str(sshclient.AIProviderOpenAICompat).Str(", ").
				Str(sshclient.AIProviderAnthropic).Str(", ").
				Str(sshclient.AIProviderOpenAI).Byte(')').String(),
		)
	}
	if !modelSeen {
		return AIForwardMeta{}, aiDisabledWarning("missing " + sshclient.EnvAIModel)
	}
	if warn := validateAIModelHint(modelVal); warn != "" {
		return AIForwardMeta{}, aiDisabledWarning(warn)
	}

	return AIForwardMeta{
		Enabled:  true,
		Provider: providerVal,
		Model:    modelVal,
	}, ""
}

func validateAIModelHint(model string) string {
	if model == "" {
		return sshclient.EnvAIModel + " is empty"
	}
	if len(model) > sshclient.MaxAIModelBytes {
		var tb textbuf.Buffer
		return tb.Str(sshclient.EnvAIModel).Str(" exceeds ").Int(int64(sshclient.MaxAIModelBytes)).Str(" bytes").String()
	}
	for i := range len(model) {
		b := model[i]
		if b < 0x20 {
			return sshclient.EnvAIModel + " contains a control character"
		}
		if b == 0x7f {
			return sshclient.EnvAIModel + " contains a control character"
		}
	}
	return ""
}

func aiDisabledWarning(reason string) string {
	var tb textbuf.Buffer
	return tb.Str("AI forwarding disabled for this session: ").Str(reason).
		Str(". Ordinary SSH login succeeded; fix your client AI profile or reconnect with 'ze cli --remote <host:port>'.").String()
}

type openAIChannelResult struct {
	ch   gossh.Channel
	reqs <-chan *gossh.Request
	err  error
}

type openAIChannelCancel struct {
	mu       sync.Mutex
	canceled bool
}

// openReverseAIChannel runs sshConn.OpenChannel for one dial attempt. It exits
// as soon as OpenChannel returns; if cancel.canceled became true before
// OpenChannel finished, it closes the opened channel and drains its requests
// inline so nothing leaks.
func openReverseAIChannel(sshConn gossh.Conn, cancel *openAIChannelCancel, resCh chan<- openAIChannelResult) {
	ch, reqs, err := sshConn.OpenChannel(sshclient.ChannelTypeAIForward, nil)
	cancel.mu.Lock()
	if cancel.canceled {
		cancel.mu.Unlock()
		if err == nil {
			_ = ch.Close() //nolint:errcheck // closing channel opened after caller canceled
			discardReverseAIChannelRequests(reqs)
		}
		return
	}
	// resCh has capacity 1, so this send never blocks while holding cancel.mu.
	resCh <- openAIChannelResult{ch: ch, reqs: reqs, err: err}
	cancel.mu.Unlock()
}

// newReverseAIChannelDialer returns a DialContext closure that opens a
// server-to-client ze-ai-forward@ze-software.com SSH channel on sess's
// underlying gossh.Conn. Callers MUST close each returned net.Conn to stop its
// cancellation hook and exit the request-discard goroutine.
func newReverseAIChannelDialer(sess ssh.Session) func(ctx context.Context, network, addr string) (net.Conn, error) {
	sshConn, ok := sess.Context().Value(ssh.ContextKeyConn).(gossh.Conn)
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ok {
			return nil, missingSSHConnError()
		}
		if sshConn == nil {
			return nil, missingSSHConnError()
		}

		resCh := make(chan openAIChannelResult, 1)
		cancel := &openAIChannelCancel{}
		// openReverseAIChannel exits when OpenChannel returns and closes any
		// late channel if ctx cancels first.
		go openReverseAIChannel(sshConn, cancel, resCh)

		select {
		case <-ctx.Done():
			cancel.mu.Lock()
			cancel.canceled = true
			cancel.mu.Unlock()
			select {
			case res := <-resCh:
				if res.err == nil {
					_ = res.ch.Close() //nolint:errcheck // closing channel opened right as ctx canceled
					// Exits when res.ch closes, closing the SSH request stream.
					go discardReverseAIChannelRequests(res.reqs)
				}
			default:
			}
			return nil, ctx.Err()
		case res := <-resCh:
			if res.err != nil {
				return nil, opererr.Wrap(
					res.err,
					"AI forwarding channel could not be opened",
					"the SSH client refused or closed the "+sshclient.ChannelTypeAIForward+" reverse channel",
					"verify AI forwarding is enabled in ~/.config/ze/ai.conf and reconnect with 'ze cli --remote <host:port>'",
				)
			}
			// Exits when res.ch closes, closing the SSH request stream.
			go discardReverseAIChannelRequests(res.reqs)
			return newSSHChannelNetConn(ctx, res.ch, sshConn.LocalAddr(), sshConn.RemoteAddr()), nil
		}
	}
}

func missingSSHConnError() *opererr.Error {
	return opererr.New(
		"AI forwarding channel cannot be opened",
		"the SSH session has no underlying connection handle for reverse channel forwarding",
		"reconnect interactively with 'ze cli --remote <host:port>' and an active profile in ~/.config/ze/ai.conf",
	)
}

// discardReverseAIChannelRequests drains incoming SSH channel requests until
// the owning gossh.Channel closes and closes the request channel.
func discardReverseAIChannelRequests(reqs <-chan *gossh.Request) {
	gossh.DiscardRequests(reqs)
}

type sshChannelNetConn struct {
	gossh.Channel
	localAddr  net.Addr
	remoteAddr net.Addr
	stopCancel func() bool
	closeOnce  sync.Once
	closeErr   error
}

func newSSHChannelNetConn(ctx context.Context, ch gossh.Channel, localAddr, remoteAddr net.Addr) *sshChannelNetConn {
	if localAddr == nil {
		localAddr = sshChannelAddr("ssh-ai-local")
	}
	if remoteAddr == nil {
		remoteAddr = sshChannelAddr("ssh-ai-remote")
	}
	stop := context.AfterFunc(ctx, func() {
		_ = ch.Close() //nolint:errcheck // unblock pending reads/writes when turn context cancels
	})
	return &sshChannelNetConn{
		Channel:    ch,
		localAddr:  localAddr,
		remoteAddr: remoteAddr,
		stopCancel: stop,
	}
}

func (c *sshChannelNetConn) Close() error {
	c.closeOnce.Do(func() {
		if c.stopCancel != nil {
			c.stopCancel()
		}
		c.closeErr = c.Channel.Close()
		if errors.Is(c.closeErr, io.EOF) {
			c.closeErr = nil
		}
	})
	return c.closeErr
}

func (c *sshChannelNetConn) LocalAddr() net.Addr              { return c.localAddr }
func (c *sshChannelNetConn) RemoteAddr() net.Addr             { return c.remoteAddr }
func (c *sshChannelNetConn) SetDeadline(time.Time) error      { return nil }
func (c *sshChannelNetConn) SetReadDeadline(time.Time) error  { return nil }
func (c *sshChannelNetConn) SetWriteDeadline(time.Time) error { return nil }

type sshChannelAddr string

func (a sshChannelAddr) Network() string { return "ssh-channel" }
func (a sshChannelAddr) String() string  { return string(a) }
