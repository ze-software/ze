// Design: docs/architecture/hub-architecture.md -- live SIGHUP auth-reload refusal fixtures for gNMI and looking glass (AC-12).
// Related: register_mgmt_auth_reload.go -- registers these fixture drivers.
// Related: login_service_helpers.go -- shared lsManagedDaemon, TCP readiness, and SIGHUP helpers.
// Related: gnmi_auth_fixtures.go -- shared gNMI secret metadata helpers.
// Related: lg_auth_fixtures.go -- shared HTTP request helpers.

package fixture

import (
	"bytes"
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
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	marGNMIBootSecret    = "gnmi-reload-boot-s3cret"    //nolint:gosec // test fixture credential
	marGNMIRotatedSecret = "gnmi-reload-rotated-s3cret" //nolint:gosec // test fixture credential
	marLGBootSecret      = "lg-reload-boot-s3cret"      //nolint:gosec // test fixture credential
	marLGRotatedSecret   = "lg-reload-rotated-s3cret"   //nolint:gosec // test fixture credential

	marRouterIDBoot     = "1.2.3.4"
	marRouterIDRefused1 = "9.9.9.1"
	marRouterIDRefused2 = "9.9.9.2"
	marRouterIDRefused3 = "9.9.9.3"
	marRouterIDControl  = "1.2.3.9"

	marReloadErrorMarker = "reload error: "
	marWildcardIP        = "0.0.0.0"
	marInvalidRemedy     = "ze signal restart"
)

type marTLSPair struct {
	certFile string
	keyFile  string
	pool     *x509.CertPool
}

func marWriteSelfSignedTLS(dir, stem, commonName string) (marTLSPair, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return marTLSPair{}, fmt.Errorf("generate ECDSA key: %w", err)
	}
	notBefore := time.Now().Add(-time.Hour)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             notBefore,
		NotAfter:              notBefore.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return marTLSPair{}, fmt.Errorf("create certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return marTLSPair{}, fmt.Errorf("marshal private key: %w", err)
	}
	var certBuf, keyBuf bytes.Buffer
	if err := pem.Encode(&certBuf, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		return marTLSPair{}, fmt.Errorf("encode cert PEM: %w", err)
	}
	if err := pem.Encode(&keyBuf, &pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}); err != nil {
		return marTLSPair{}, fmt.Errorf("encode key PEM: %w", err)
	}
	certFile := filepath.Join(dir, stem+".pem")
	keyFile := filepath.Join(dir, stem+".key")
	if err := os.WriteFile(certFile, certBuf.Bytes(), 0o600); err != nil {
		return marTLSPair{}, fmt.Errorf("write cert %s: %w", certFile, err)
	}
	if err := os.WriteFile(keyFile, keyBuf.Bytes(), 0o600); err != nil {
		return marTLSPair{}, fmt.Errorf("write key %s: %w", keyFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certBuf.Bytes()) {
		return marTLSPair{}, errors.New("parse generated TLS certificate PEM")
	}
	return marTLSPair{certFile: certFile, keyFile: keyFile, pool: pool}, nil
}

func marTriggerRefusedReload(ctx context.Context, daemon *lsManagedDaemon, cfgPath, content string, wantRefusalCount, wantCompleteCount int) (string, error) {
	beforeLog := daemon.logText()
	if err := lsWriteFile(cfgPath, content); err != nil {
		return "", err
	}
	if err := daemon.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		return "", fmt.Errorf("send SIGHUP: %w", err)
	}
	if !Poll(ctx, WaitAttempts(40, lsPollDelay, lsPollAttempts), lsPollDelay, func() bool {
		return strings.Count(daemon.logText(), marReloadErrorMarker) >= wantRefusalCount
	}) {
		return "", fmt.Errorf("daemon did not report reload refusal #%d:\n%s", wantRefusalCount, daemon.logText())
	}
	afterLog := daemon.logText()
	if got := strings.Count(afterLog, lsReloadComplete); got != wantCompleteCount {
		return "", fmt.Errorf("refused reload unexpectedly incremented %q count to %d (want %d):\n%s",
			lsReloadComplete, got, wantCompleteCount, afterLog)
	}
	delta := afterLog
	if len(beforeLog) < len(afterLog) {
		delta = afterLog[len(beforeLog):]
	}
	return delta, nil
}

func marAssertRefusalMessage(delta string, wantLeaves []string, forbidden ...string) error {
	for _, leaf := range wantLeaves {
		if !strings.Contains(delta, leaf) {
			return fmt.Errorf("refusal log missing leaf %q:\n%s", leaf, delta)
		}
	}
	remedy := privilege.RestartRemedy()
	if !strings.Contains(delta, remedy) {
		return fmt.Errorf("refusal log missing restart remedy %q:\n%s", remedy, delta)
	}
	if strings.Contains(delta, marInvalidRemedy) {
		return fmt.Errorf("refusal log must not name %q:\n%s", marInvalidRemedy, delta)
	}
	for _, secret := range forbidden {
		if strings.Contains(delta, secret) {
			return fmt.Errorf("refusal log leaked secret value %q:\n%s", secret, delta)
		}
	}
	return nil
}

func marBuildGNMIConfig(port, authMode, secret, certFile, keyFile, routerID string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n\tgnmi {\n\t\tenabled true;\n")
	tb.Str("\t\tauth-mode ").Str(authMode).Str(";\n")
	if secret != "" {
		tb.Str("\t\tsecret \"").Str(secret).Str("\";\n")
	}
	if certFile != "" || keyFile != "" {
		tb.Str("\t\ttls {\n")
		if certFile != "" {
			tb.Str("\t\t\tcert \"").Str(certFile).Str("\";\n")
		}
		if keyFile != "" {
			tb.Str("\t\t\tkey \"").Str(keyFile).Str("\";\n")
		}
		tb.Str("\t\t}\n")
	}
	tb.Str("\t\tserver main { ip 127.0.0.1; port ").Str(port).Str("; }\n")
	tb.Str("\t}\n}\n")
	tb.Str("bgp {\n\trouter-id ").Str(routerID).Str(";\n\tsession { asn { local 65000; } }\n}\n")
	return tb.String()
}

func marNewTLSGNMIClient(port string, pool *x509.CertPool) (*grpc.ClientConn, gpb.GNMIClient, error) {
	tlsCfg := &tls.Config{
		RootCAs:    pool,
		ServerName: lsLoopbackHost,
		MinVersion: tls.VersionTLS12,
	}
	conn, err := grpc.NewClient(lsHostPort(port), grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		return nil, nil, err
	}
	return conn, gpb.NewGNMIClient(conn), nil
}

func marGNMIGetRouterIDWithSecret(ctx context.Context, client gpb.GNMIClient, secret string) (string, error) {
	reqCtx, cancel := gaGNMISecretContext(ctx, secret)
	defer cancel()
	resp, err := client.Get(reqCtx, &gpb.GetRequest{
		Encoding: gpb.Encoding_JSON_IETF,
		Path:     []*gpb.Path{liBGPRouterIDPath()},
	})
	if err != nil {
		return "", err
	}
	if len(resp.GetNotification()) != 1 {
		return "", fmt.Errorf("gNMI Get returned %d notifications, want 1", len(resp.GetNotification()))
	}
	updates := resp.GetNotification()[0].GetUpdate()
	if len(updates) != 1 {
		return "", fmt.Errorf("gNMI Get returned %d updates, want 1", len(updates))
	}
	return updates[0].GetVal().GetStringVal(), nil
}

// marFixtureGNMIAuthReloadRefused proves AC-12 for gNMI on a live daemon:
// SIGHUP reloads changing gNMI auth-mode, secret, or TLS files are each
// refused before any plugin applies, naming the changed leaf and
// privilege.RestartRemedy(), preserving accepted config and boot identity,
// while an unchanged control reload applies cleanly.
func marFixtureGNMIAuthReloadRefused(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: reload/gnmi-auth-reload-refused <gnmi-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "gnmi-auth-reload-refused-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	tls1, err := marWriteSelfSignedTLS(workDir, "gnmi-boot", "gnmi-boot-cert")
	if err != nil {
		return err
	}
	tls2, err := marWriteSelfSignedTLS(workDir, "gnmi-next", "gnmi-next-cert")
	if err != nil {
		return err
	}

	cfgPath := filepath.Join(workDir, "ze.conf")
	bootCfg := marBuildGNMIConfig(gnmiPort, gaAuthModeSecret, marGNMIBootSecret, tls1.certFile, tls1.keyFile, marRouterIDBoot)
	if err := lsWriteFile(cfgPath, bootCfg); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}

	conn, client, err := marNewTLSGNMIClient(gnmiPort, tls1.pool)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	gotID, err := marGNMIGetRouterIDWithSecret(ctx, client, marGNMIBootSecret)
	if err != nil {
		return fmt.Errorf("initial gNMI Get with boot secret failed: %w", err)
	}
	if gotID != marRouterIDBoot {
		return fmt.Errorf("initial router-id = %q, want %q", gotID, marRouterIDBoot)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI started over TLS in auth-mode secret and served boot router-id")

	// 1. Changing auth-mode (secret -> none) plus router-id must be refused.
	modeEdit := marBuildGNMIConfig(gnmiPort, gaAuthModeNone, "", tls1.certFile, tls1.keyFile, marRouterIDRefused1)
	delta, err := marTriggerRefusedReload(ctx, daemon, cfgPath, modeEdit, 1, 0)
	if err != nil {
		return err
	}
	if err := marAssertRefusalMessage(delta, []string{"environment gnmi auth-mode"}, marGNMIBootSecret); err != nil {
		return err
	}
	if _, noAuthErr := marGNMIGetRouterIDWithSecret(ctx, client, ""); status.Code(noAuthErr) != codes.Unauthenticated {
		return fmt.Errorf("unauthenticated Get after refused auth-mode reload = %s, want Unauthenticated: %w", status.Code(noAuthErr), noAuthErr)
	}
	gotID, err = marGNMIGetRouterIDWithSecret(ctx, client, marGNMIBootSecret)
	if err != nil {
		return fmt.Errorf("boot secret Get after refused auth-mode reload failed: %w", err)
	}
	if gotID != marRouterIDBoot {
		return fmt.Errorf("router-id changed to %q after refused auth-mode reload, want %q", gotID, marRouterIDBoot)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI auth-mode reload refused naming environment gnmi auth-mode and restart remedy")

	// 2. Changing secret plus router-id must be refused.
	secretEdit := marBuildGNMIConfig(gnmiPort, gaAuthModeSecret, marGNMIRotatedSecret, tls1.certFile, tls1.keyFile, marRouterIDRefused2)
	delta, err = marTriggerRefusedReload(ctx, daemon, cfgPath, secretEdit, 2, 0)
	if err != nil {
		return err
	}
	if err := marAssertRefusalMessage(delta, []string{"environment gnmi secret"}, marGNMIBootSecret, marGNMIRotatedSecret); err != nil {
		return err
	}
	if _, newSecErr := marGNMIGetRouterIDWithSecret(ctx, client, marGNMIRotatedSecret); status.Code(newSecErr) != codes.Unauthenticated {
		return fmt.Errorf("rotated secret Get after refused secret reload = %s, want Unauthenticated: %w", status.Code(newSecErr), newSecErr)
	}
	gotID, err = marGNMIGetRouterIDWithSecret(ctx, client, marGNMIBootSecret)
	if err != nil {
		return fmt.Errorf("boot secret Get after refused secret reload failed: %w", err)
	}
	if gotID != marRouterIDBoot {
		return fmt.Errorf("router-id changed to %q after refused secret reload, want %q", gotID, marRouterIDBoot)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI secret reload refused naming environment gnmi secret and restart remedy")

	// 3. Changing TLS cert/key plus router-id must be refused.
	tlsEdit := marBuildGNMIConfig(gnmiPort, gaAuthModeSecret, marGNMIBootSecret, tls2.certFile, tls2.keyFile, marRouterIDRefused3)
	delta, err = marTriggerRefusedReload(ctx, daemon, cfgPath, tlsEdit, 3, 0)
	if err != nil {
		return err
	}
	if err := marAssertRefusalMessage(delta, []string{"environment gnmi tls cert", "environment gnmi tls key"}, marGNMIBootSecret); err != nil {
		return err
	}
	// Fresh TLS connection trusting only tls1 proves boot TLS material stayed active.
	verifyConn, verifyClient, err := marNewTLSGNMIClient(gnmiPort, tls1.pool)
	if err != nil {
		return err
	}
	defer verifyConn.Close() //nolint:errcheck // fixture teardown
	gotID, err = marGNMIGetRouterIDWithSecret(ctx, verifyClient, marGNMIBootSecret)
	if err != nil {
		return fmt.Errorf("boot TLS Get after refused TLS reload failed: %w", err)
	}
	if gotID != marRouterIDBoot {
		return fmt.Errorf("router-id changed to %q after refused TLS reload, want %q", gotID, marRouterIDBoot)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI TLS reload refused naming environment gnmi tls cert/key and restart remedy")

	// 4. Control: unchanged gNMI settings allow unrelated BGP router-id reload.
	controlCfg := marBuildGNMIConfig(gnmiPort, gaAuthModeSecret, marGNMIBootSecret, tls1.certFile, tls1.keyFile, marRouterIDControl)
	if err := lsWriteFile(cfgPath, controlCfg); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx, 1); err != nil {
		return err
	}
	gotID, err = marGNMIGetRouterIDWithSecret(ctx, verifyClient, marGNMIBootSecret)
	if err != nil {
		return fmt.Errorf("gNMI Get after control reload failed: %w", err)
	}
	if gotID != marRouterIDControl {
		return fmt.Errorf("router-id after control reload = %q, want %q", gotID, marRouterIDControl)
	}
	fmt.Fprintln(os.Stderr, "OK: unchanged gNMI settings allowed unrelated BGP reload")
	return nil
}

func marBuildLGConfig(ip, port, authMode, secret, routerID string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n\tlooking-glass {\n\t\tenabled true;\n")
	tb.Str("\t\tauth-mode ").Str(authMode).Str(";\n")
	if secret != "" {
		tb.Str("\t\tsecret \"").Str(secret).Str("\";\n")
	}
	tb.Str("\t\tserver main { ip ").Str(ip).Str("; port ").Str(port).Str("; tls false; }\n")
	tb.Str("\t}\n}\n")
	tb.Str("bgp {\n\trouter-id ").Str(routerID).Str(";\n\tsession { asn { local 65000; } }\n}\n")
	return tb.String()
}

func marLGStatusRouterID(ctx context.Context, client *http.Client, port, bearerSecret string) (int, string, error) {
	var headers map[string]string
	if bearerSecret != "" {
		headers = map[string]string{lsHeaderAuth: lsBearerPrefix + bearerSecret}
	}
	resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(port, liLGStatusPath), "", headers)
	if err != nil {
		return 0, "", err
	}
	if resp.status != http.StatusOK {
		return resp.status, "", nil
	}
	var decoded struct {
		Status struct {
			RouterID string `json:"router_id"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(resp.body), &decoded); err != nil {
		return resp.status, "", fmt.Errorf("decode LG status JSON: %w (body: %s)", err, resp.body)
	}
	return resp.status, decoded.Status.RouterID, nil
}

// marFixtureLGAuthReloadRefused proves AC-12 for looking glass on a live
// daemon: changing a running LG's auth-mode or secret refuses SIGHUP before
// any plugin applies (naming the changed leaf and privilege.RestartRemedy(),
// preserving boot identity and BGP router-id), unchanged settings allow a
// control BGP reload, AND an unchanged open-mode LG can migrate to a public
// non-loopback address on reload.
func marFixtureLGAuthReloadRefused(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/lg-auth-reload-refused <port1> <port2>")
	}
	port1, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	port2, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}

	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	// Part 1: running secret-mode LG refuses auth-mode and secret changes.
	if err := marRunLGSecretReloadRefusalPhase(ctx, client, port1); err != nil {
		return err
	}

	// Part 2: unchanged open-mode LG migrates to a non-loopback (0.0.0.0) address.
	return marRunLGOpenPublicMigrationPhase(ctx, client, port1, port2)
}

func marAssertLGStatusRouterID(ctx context.Context, client *http.Client, port, bearerSecret, wantRouterID, label string) error {
	code, routerID, err := marLGStatusRouterID(ctx, client, port, bearerSecret)
	if err != nil {
		return fmt.Errorf("%s failed: %w", label, err)
	}
	if code != http.StatusOK {
		return fmt.Errorf("%s status = %d, want 200", label, code)
	}
	if routerID != wantRouterID {
		return fmt.Errorf("%s router-id = %q, want %q", label, routerID, wantRouterID)
	}
	return nil
}

func marAssertLGStatusUnauthorized(ctx context.Context, client *http.Client, port, bearerSecret, label string) error {
	code, _, err := marLGStatusRouterID(ctx, client, port, bearerSecret)
	if err != nil {
		return fmt.Errorf("%s request failed: %w", label, err)
	}
	if code != http.StatusUnauthorized {
		return fmt.Errorf("%s status = %d, want 401", label, code)
	}
	return nil
}

func marRunLGSecretReloadRefusalPhase(ctx context.Context, client *http.Client, port string) error {
	workDir, err := os.MkdirTemp("", "lg-auth-reload-refused-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	cfgPath := filepath.Join(workDir, "ze.conf")
	bootCfg := marBuildLGConfig(lsLoopbackHost, port, gaAuthModeSecret, marLGBootSecret, marRouterIDBoot)
	if err := lsWriteFile(cfgPath, bootCfg); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, port, lgaLabelLG); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}

	if err := marAssertLGStatusRouterID(ctx, client, port, marLGBootSecret, marRouterIDBoot, "initial LG status"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: looking glass started in auth-mode secret and served boot router-id")

	// 1. Changing auth-mode (secret -> open) plus router-id must be refused.
	modeEdit := marBuildLGConfig(lsLoopbackHost, port, "open", "", marRouterIDRefused1)
	delta, err := marTriggerRefusedReload(ctx, daemon, cfgPath, modeEdit, 1, 0)
	if err != nil {
		return err
	}
	if err := marAssertRefusalMessage(delta, []string{"environment looking-glass auth-mode"}, marLGBootSecret); err != nil {
		return err
	}
	if err := marAssertLGStatusUnauthorized(ctx, client, port, "", "unauthenticated LG status after refused auth-mode reload"); err != nil {
		return err
	}
	if err := marAssertLGStatusRouterID(ctx, client, port, marLGBootSecret, marRouterIDBoot, "boot secret LG status after refused auth-mode reload"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: looking-glass auth-mode reload refused naming environment looking-glass auth-mode and restart remedy")

	// 2. Changing secret plus router-id must be refused.
	secretEdit := marBuildLGConfig(lsLoopbackHost, port, gaAuthModeSecret, marLGRotatedSecret, marRouterIDRefused2)
	delta, err = marTriggerRefusedReload(ctx, daemon, cfgPath, secretEdit, 2, 0)
	if err != nil {
		return err
	}
	if err := marAssertRefusalMessage(delta, []string{"environment looking-glass secret"}, marLGBootSecret, marLGRotatedSecret); err != nil {
		return err
	}
	if err := marAssertLGStatusUnauthorized(ctx, client, port, marLGRotatedSecret, "rotated secret LG status after refused secret reload"); err != nil {
		return err
	}
	if err := marAssertLGStatusRouterID(ctx, client, port, marLGBootSecret, marRouterIDBoot, "boot secret LG status after refused secret reload"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: looking-glass secret reload refused naming environment looking-glass secret and restart remedy")

	// 3. Control: unchanged LG auth settings allow unrelated BGP router-id reload.
	controlCfg := marBuildLGConfig(lsLoopbackHost, port, gaAuthModeSecret, marLGBootSecret, marRouterIDControl)
	if err := lsWriteFile(cfgPath, controlCfg); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx, 1); err != nil {
		return err
	}
	if err := marAssertLGStatusRouterID(ctx, client, port, marLGBootSecret, marRouterIDControl, "LG status after control reload"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: unchanged looking-glass settings allowed unrelated BGP reload")
	return nil
}

func marRunLGOpenPublicMigrationPhase(ctx context.Context, client *http.Client, port1, port2 string) error {
	workDir, err := os.MkdirTemp("", "lg-open-public-migrate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	cfgPath := filepath.Join(workDir, "ze.conf")
	bootCfg := marBuildLGConfig(lsLoopbackHost, port1, "open", "", marRouterIDBoot)
	if err := lsWriteFile(cfgPath, bootCfg); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, port1, lgaLabelLG); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}
	if err := marAssertLGStatusRouterID(ctx, client, port1, "", marRouterIDBoot, "open-mode LG initial status"); err != nil {
		return err
	}

	// Move unchanged auth-mode open LG to non-loopback 0.0.0.0:<port2>.
	migratedCfg := marBuildLGConfig(marWildcardIP, port2, "open", "", marRouterIDControl)
	if err := lsWriteFile(cfgPath, migratedCfg); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx, 1); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, port2, lgaLabelLG); err != nil {
		return fmt.Errorf("migrated open-mode LG did not listen on port %s: %w\n%s", port2, err, daemon.logText())
	}
	if err := marAssertLGStatusRouterID(ctx, client, port2, "", marRouterIDControl, "migrated open-mode LG status"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: unchanged open-mode looking glass migrated to public address 0.0.0.0 on reload")
	return nil
}
