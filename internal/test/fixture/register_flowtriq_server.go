// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- HTTPS Flowtriq mock server and bus attack emitter for functional tests
// Related: internal/plugins/ddos/flowtriq/client.go -- client under test

package fixture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	flowtriqServerReady = "FLOWTRIQ: listening on "
	ddosEmitAttackName  = "ddos-emit-attack"
)

func init() {
	Register("flowtriq/server", flowtriqMockServer)
	Register("ddos/emit-attack", ddosEmitAttack)
}

func serveFlowtriqTLS(srv *http.Server, tlsLn net.Listener, errCh chan<- error) {
	if serveErr := srv.Serve(tlsLn); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		errCh <- serveErr
	}
	close(errCh)
}

// flowtriqMockServer runs a self-signed HTTPS mock of the Flowtriq API on
// 127.0.0.1:<port>, writes its CA/server certificate PEM to <cert-pem-out>
// before announcing readiness, and appends `<remote-ip> <method> <path>\n` to
// <peer-log> for every incoming request.
func flowtriqMockServer(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("flowtriq/server: usage: le test fixture flowtriq/server <port> <cert-pem-out> <peer-log>")
	}
	port, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil {
		return fmt.Errorf("flowtriq/server: invalid port %q: %w", args[0], err)
	}
	if port == 0 {
		return errors.New("flowtriq/server: port must be non-zero")
	}
	certOut := args[1]
	peerLog := args[2]

	tlsCert, pemBytes, err := generateLoopbackSelfSignedCert()
	if err != nil {
		return fmt.Errorf("flowtriq/server: generate cert: %w", err)
	}
	if err := busWriteAtomicFile(certOut, string(pemBytes)); err != nil {
		return fmt.Errorf("flowtriq/server: write cert %s: %w", certOut, err)
	}

	var logMu sync.Mutex
	var incSeq int64
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		host, _, splitErr := net.SplitHostPort(r.RemoteAddr)
		if splitErr != nil {
			host = r.RemoteAddr
		}
		logMu.Lock()
		incSeq++
		id := incSeq
		if f, openErr := os.OpenFile(peerLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil { //nolint:gosec // test fixture peer-log path
			var lb textbuf.Buffer
			lb.Str(host).Byte(' ').Str(r.Method).Byte(' ').Str(r.URL.Path).Byte('\n')
			_, _ = f.Write(lb.Bytes())
			_ = f.Close()
		}
		logMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/agent/incidents") {
			w.WriteHeader(http.StatusCreated)
			var rb textbuf.Buffer
			rb.Str(`{"uuid":"inc-`).Int(id).Str(`"}`)
			_, _ = w.Write(rb.Bytes())
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	})

	addr := net.JoinHostPort(addrLoopback, args[0])
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("flowtriq/server: listen %s: %w", addr, err)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{tlsCert},
	})
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go serveFlowtriqTLS(srv, tlsLn, errCh)

	if _, err := fmt.Fprintln(os.Stdout, flowtriqServerReady+addr); err != nil {
		_ = srv.Close()
		serveErr := <-errCh
		_ = serveErr
		return fmt.Errorf("flowtriq/server: ready line: %w", err)
	}

	select {
	case <-ctx.Done():
		_ = srv.Close()
		serveErr := <-errCh
		_ = serveErr
		return nil
	case serveErr := <-errCh:
		return serveErr
	}
}

func generateLoopbackSelfSignedCert() (tls.Certificate, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	now := time.Now().Add(-time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: addrLoopback},
		NotBefore:             now,
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP(addrLoopback)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: pemCertificate, Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	return pair, certPEM, nil
}

// ddosEmitAttack is an external bus plugin fixture that emits scripted DDoS
// detector events (attack-detected + attack-characterized, plus attack-cleared
// before any subsequent round) in response to trigger files.
// Usage: le test fixture ddos/emit-attack <trigger1> <done1> [<trigger2> <done2> ...].
func ddosEmitAttack(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("ddos/emit-attack: usage: le test fixture ddos/emit-attack <trigger1> <done1> [<trigger2> <done2> ...]")
	}
	if len(args)%2 != 0 {
		return errors.New("ddos/emit-attack: trigger/done arguments must be paired")
	}
	registration := &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
		Sends: []sdk.MessageSendDecl{
			{Message: ddosevent.Namespace + ":" + ddosevent.Detected.EventType()},
			{Message: ddosevent.Namespace + ":" + ddosevent.Characterized.EventType()},
			{Message: ddosevent.Namespace + ":" + ddosevent.Cleared.EventType()},
		},
	}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	plugin, err := newObserver(ddosEmitAttackName)
	if err != nil {
		return fmt.Errorf("connect %s: %w", ddosEmitAttackName, err)
	}
	defer plugin.Close() //nolint:errcheck // best-effort cleanup

	started := make(chan struct{})
	result := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		close(started)
		go ddosEmitAttackWorker(ctx, plugin, args, result)
		return nil
	})
	return awaitObserverResult(started, result, plugin.Run(ctx, registration))
}

func ddosEmitAttackWorker(ctx context.Context, plugin *sdk.Plugin, args []string, result chan<- error) {
	err := invokeScenario(ctx, plugin, func(ctx context.Context, plugin *sdk.Plugin) error {
		target := ddosevent.VectorTuple{
			DstPrefix: netip.MustParsePrefix("198.51.100.10/32"),
			Proto:     17,
			DstPort:   53,
		}
		emitJSON := func(eventType string, payload any) error {
			raw, marshalErr := json.Marshal(payload)
			if marshalErr != nil {
				return fmt.Errorf("marshal %s: %w", eventType, marshalErr)
			}
			if _, emitErr := plugin.EmitEventApplied(ctx, ddosevent.Namespace, eventType, "", "", string(raw)); emitErr != nil {
				return fmt.Errorf("emit %s: %w", eventType, emitErr)
			}
			return nil
		}
		const flowtriqAttackIface = "flowtriq0"
		for i := 0; i < len(args); i += 2 {
			triggerFile, doneFile := args[i], args[i+1]
			if triggerFile != "immediate" {
				if err := busPollFile(ctx, triggerFile); err != nil {
					return fmt.Errorf("wait for %s: %w", triggerFile, err)
				}
			}
			if i > 0 {
				cleared := &ddosevent.AttackCleared{
					Interface:  flowtriqAttackIface,
					Target:     target,
					Observable: true,
				}
				if err := emitJSON(ddosevent.Cleared.EventType(), cleared); err != nil {
					return err
				}
			}
			detected := &ddosevent.AttackDetected{
				Interface:  flowtriqAttackIface,
				Target:     target,
				Family:     ddosevent.FamilyUDPFlood,
				Severity:   ddosevent.SeverityCritical,
				Direction:  ddosevent.DirectionRemote,
				PeakRxPps:  50000,
				PeakRxBps:  40000000,
				Observable: true,
			}
			if err := emitJSON(ddosevent.Detected.EventType(), detected); err != nil {
				return err
			}
			characterized := &ddosevent.AttackCharacterized{
				Interface:  flowtriqAttackIface,
				Target:     target,
				Family:     ddosevent.FamilyUDPFlood,
				Severity:   ddosevent.SeverityCritical,
				Confidence: 85,
				Direction:  ddosevent.DirectionRemote,
				PeakRxPps:  50000,
				PeakRxBps:  40000000,
				Observable: true,
			}
			if err := emitJSON(ddosevent.Characterized.EventType(), characterized); err != nil {
				return err
			}
			if err := busWriteAtomicFile(doneFile, "done\n"); err != nil {
				return err
			}
		}
		return nil
	})
	ReportFailure(err)
	result <- err
	_ = plugin.Close() //nolint:errcheck // scenario complete
}
