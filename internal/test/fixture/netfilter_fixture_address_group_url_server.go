// Design: docs/architecture/address-group-owner.md -- in-process HTTP/HTTPS list publisher and daemon helpers for URL address-group fixtures.
// Related: netfilter_fixture_address_group_url.go -- the scenario drivers built on this publisher.
// Related: netfilter_fixture_address_group.go -- shared address-group constants and nftables helpers.
// Related: plugin_shell_extra_1.go -- extra1StartDaemon used to start isolated daemon instances.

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
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	agURLPollAttempts = 200
	agURLPollDelay    = 100 * time.Millisecond

	agHeaderETag            = "ETag"
	agHeaderIfNoneMatch     = "If-None-Match"
	agHeaderIfModifiedSince = "If-Modified-Since"
	agHeaderContentType     = "Content-Type"
	agContentTypePlainText  = "text/plain; charset=utf-8"

	agStatusReloadCmd = "show system reload | status | json"
	agShowGroupCmd    = "show policy address-group"
	agUpdateGroupCmd  = "update policy address-group "
	agClearGroupCmd   = "clear policy address-group "
)

// addressGroupURLResource configures one route served by addressGroupURLPublisher.
// Setting modTime to zero omits Last-Modified; setting etag to empty omits ETag.
// Setting mismatch304ETag causes the next conditional request on this route to
// receive 304 Not Modified with that mismatched ETag once, after which the flag
// clears so the client's immediate unconditional GET receives 200 OK.
type addressGroupURLResource struct {
	name            string
	body            []byte
	modTime         time.Time
	etag            string
	statusOverride  int
	mismatch304ETag string
}

// addressGroupHTTPRequest records one observed HTTP request and its response status.
type addressGroupHTTPRequest struct {
	Path            string
	IfNoneMatch     string
	IfModifiedSince string
	Status          int
}

// statusCaptureWriter captures the HTTP status code written by http.ServeContent.
// When http.ServeContent returns 304 Not Modified with an ETag set, Go's
// writeNotModified strips Last-Modified; restoring modTime here preserves
// RFC 9111 Section 4.3.4 header-update coverage for servers that send both.
type statusCaptureWriter struct {
	http.ResponseWriter
	status  int
	modTime time.Time
}

// WriteHeader records the status code before delegating to the underlying ResponseWriter.
func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	if code == http.StatusNotModified && !w.modTime.IsZero() && w.Header().Get("Last-Modified") == "" {
		w.Header().Set("Last-Modified", w.modTime.UTC().Format(http.TimeFormat))
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write ensures an implicit 200 status is recorded when WriteHeader was not called.
func (w *statusCaptureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

// addressGroupURLPublisher is an in-process HTTP or HTTPS list publisher backed
// by net/http's http.ServeContent. Safe for concurrent use.
type addressGroupURLPublisher struct {
	mu        sync.Mutex
	server    *httptest.Server
	caDir     string
	caFile    string
	tlsCert   *tls.Certificate
	resources map[string]addressGroupURLResource
	requests  []addressGroupHTTPRequest
}

// newAddressGroupHTTPPublisher starts a plain HTTP list publisher on 127.0.0.1:0.
// The caller MUST call close when done.
func newAddressGroupHTTPPublisher() *addressGroupURLPublisher {
	pub := &addressGroupURLPublisher{
		resources: make(map[string]addressGroupURLResource),
	}
	pub.server = httptest.NewServer(http.HandlerFunc(pub.serveHTTP))
	return pub
}

// newAddressGroupHTTPSPublisher starts an HTTPS list publisher on 127.0.0.1:0
// with a generated CA whose certificate is written to a temp PEM file suitable
// for SSL_CERT_FILE. The server's leaf certificate can be swapped live via
// setCertificate to exercise TLS verification failure without HTTP fallback.
// The caller MUST call close when done.
func newAddressGroupHTTPSPublisher() (*addressGroupURLPublisher, error) {
	caCert, caKey, caPEM, err := generateTestCA()
	if err != nil {
		return nil, err
	}
	leafCert, err := generateTestLeafCert(caCert, caKey, "127.0.0.1")
	if err != nil {
		return nil, err
	}
	caDir, err := os.MkdirTemp("", "ze-ag-ca-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(caDir, 0o755); err != nil { //nolint:gosec // test CA dir must be readable by child daemon
		_ = os.RemoveAll(caDir)
		return nil, err
	}
	caFile := filepath.Join(caDir, "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o644); err != nil { //nolint:gosec // public test CA certificate
		_ = os.RemoveAll(caDir)
		return nil, err
	}

	pub := &addressGroupURLPublisher{
		caDir:     caDir,
		caFile:    caFile,
		tlsCert:   &leafCert,
		resources: make(map[string]addressGroupURLResource),
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(pub.serveHTTP))
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
			pub.mu.Lock()
			defer pub.mu.Unlock()
			return pub.tlsCert, nil
		},
	}
	// Wrap the listener directly rather than calling srv.StartTLS(): StartTLS
	// populates srv.TLS.Certificates with httptest's own self-signed example.com
	// cert, causing crypto/tls to serve that cert instead of invoking GetCertificate.
	srv.Listener = tls.NewListener(srv.Listener, tlsCfg)
	srv.Start()
	srv.URL = "https://" + srv.Listener.Addr().String()
	pub.server = srv
	return pub, nil
}

// close shuts down the HTTP/HTTPS server and deletes any temporary CA directory.
func (p *addressGroupURLPublisher) close() {
	if p == nil {
		return
	}
	if p.server != nil {
		p.server.Close()
		p.server = nil
	}
	if p.caDir != "" {
		_ = os.RemoveAll(p.caDir)
		p.caDir = ""
		p.caFile = ""
	}
}

// url returns the absolute URL for path on this publisher.
func (p *addressGroupURLPublisher) url(path string) string {
	return p.server.URL + path
}

// setResource installs or replaces the served resource at path.
func (p *addressGroupURLPublisher) setResource(path string, res addressGroupURLResource) {
	p.mu.Lock()
	p.resources[path] = res
	p.mu.Unlock()
}

// setCertificate replaces the active TLS leaf certificate served on future
// handshakes and closes open client connections so subsequent fetches perform a
// fresh TLS handshake rather than reusing an HTTP/1.1 keep-alive socket.
func (p *addressGroupURLPublisher) setCertificate(cert tls.Certificate) {
	p.mu.Lock()
	c := cert
	p.tlsCert = &c
	srv := p.server
	p.mu.Unlock()
	if srv != nil {
		srv.CloseClientConnections()
	}
}

// requestsFor returns a snapshot of all recorded requests to path in arrival order.
func (p *addressGroupURLPublisher) requestsFor(path string) []addressGroupHTTPRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []addressGroupHTTPRequest
	for _, req := range p.requests {
		if req.Path == path {
			out = append(out, req)
		}
	}
	return out
}

// clearRequests drops all recorded requests.
func (p *addressGroupURLPublisher) clearRequests() {
	p.mu.Lock()
	p.requests = nil
	p.mu.Unlock()
}

func (p *addressGroupURLPublisher) serveHTTP(w http.ResponseWriter, r *http.Request) {
	inm := r.Header.Get(agHeaderIfNoneMatch)
	ims := r.Header.Get(agHeaderIfModifiedSince)

	p.mu.Lock()
	res, exists := p.resources[r.URL.Path]
	injectMismatch := ""
	if exists && res.mismatch304ETag != "" && (inm != "" || ims != "") {
		injectMismatch = res.mismatch304ETag
		res.mismatch304ETag = ""
		p.resources[r.URL.Path] = res
	}
	p.mu.Unlock()

	rec := addressGroupHTTPRequest{
		Path:            r.URL.Path,
		IfNoneMatch:     inm,
		IfModifiedSince: ims,
	}

	if !exists {
		rec.Status = http.StatusNotFound
		http.NotFound(w, r)
		p.appendRequest(rec)
		return
	}
	if res.statusOverride != 0 {
		rec.Status = res.statusOverride
		w.WriteHeader(res.statusOverride)
		p.appendRequest(rec)
		return
	}
	if injectMismatch != "" {
		w.Header().Set(agHeaderETag, injectMismatch)
		rec.Status = http.StatusNotModified
		w.WriteHeader(http.StatusNotModified)
		p.appendRequest(rec)
		return
	}

	w.Header().Set(agHeaderContentType, agContentTypePlainText)
	if res.etag != "" {
		w.Header().Set(agHeaderETag, res.etag)
	}
	cw := &statusCaptureWriter{ResponseWriter: w, modTime: res.modTime}
	name := res.name
	if name == "" {
		name = "list.txt"
	}
	http.ServeContent(cw, r, name, res.modTime, bytes.NewReader(res.body))
	if cw.status == 0 {
		cw.status = http.StatusOK
	}
	rec.Status = cw.status
	p.appendRequest(rec)
}

func (p *addressGroupURLPublisher) appendRequest(rec addressGroupHTTPRequest) {
	p.mu.Lock()
	p.requests = append(p.requests, rec)
	p.mu.Unlock()
}

// generateTestCA creates a self-signed ECDSA CA certificate and its PEM bytes.
func generateTestCA() (*x509.Certificate, *ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Ze Test Address-Group CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: pemCertificate, Bytes: der})
	return cert, key, pemBytes, nil
}

// generateTestLeafCert signs a TLS server certificate for ipOrDNS using caCert/caKey.
// When caCert is nil, the leaf certificate is self-signed and untrusted by any CA.
func generateTestLeafCert(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, ipOrDNS string) (tls.Certificate, error) {
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: ipOrDNS},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(ipOrDNS); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{ipOrDNS}
	}

	parent := tmpl
	signerKey := leafKey
	if caCert != nil && caKey != nil {
		parent = caCert
		signerKey = caKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &leafKey.PublicKey, signerKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  leafKey,
	}, nil
}

// addressGroupURLDaemon owns one isolated ze daemon started by a fixture and
// its SSH CLI client environment. NOT safe for concurrent use.
type addressGroupURLDaemon struct {
	daemon     *extra1Daemon
	workDir    string
	configPath string
	sshPort    string
	cliEnv     []string
}

// startAddressGroupURLDaemon writes configBody to workDir/configName, launches
// ze against workDir's persistent disk store, waits for SSH readiness, and
// provisions ze cli credentials into a separate client directory.
// The caller MUST call stop when done.
func startAddressGroupURLDaemon(
	ctx context.Context,
	workDir, configName, configBody, sshPort string,
	extraEnv map[string]string,
) (*addressGroupURLDaemon, error) {
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		return nil, err
	}
	configPath := filepath.Join(workDir, configName)
	if err := extra1Write(configPath, configBody); err != nil {
		return nil, err
	}
	envMap := daemonOverrides(workDir)
	maps.Copy(envMap, extraEnv)
	logPath := filepath.Join(workDir, configName+".log")
	daemon, err := extra1StartDaemon(ctx, configPath, logPath, envMap)
	if err != nil {
		return nil, err
	}

	address := net.JoinHostPort(addrLoopback, sshPort)
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		dialer := net.Dialer{Timeout: 200 * time.Millisecond}
		conn, dialErr := dialer.DialContext(ctx, "tcp", address)
		// refuse-by-default: guards Poll -- a refused dial means SSH is not listening yet.
		if dialErr != nil {
			return false
		}
		_ = conn.Close() //nolint:errcheck // probe checks listener readiness only
		return true
	}) {
		logText := daemon.contents()
		daemon.stop()
		var tb textbuf.Buffer
		tb.Str("SSH server never listened on ").Str(address).Str("\ndaemon log:\n").Str(logText)
		return nil, errors.New(tb.String())
	}

	clientDir := filepath.Join(workDir, "cli-client")
	if err := os.MkdirAll(clientDir, 0o750); err != nil {
		daemon.stop()
		return nil, err
	}
	cliEnv := envWith(os.Environ(), "ze.config.dir", clientDir)
	cliEnv = envWith(cliEnv, "ze.ssh.insecure", "true")

	if _, statErr := os.Stat(filepath.Join(clientDir, "database")); statErr != nil {
		var stdinBuf textbuf.Buffer
		stdinBuf.Str(addressGroupUser).Byte('\n').Str(addressGroupPassword).Byte('\n').
			Str(addrLoopback).Byte('\n').Str(sshPort).Byte('\n')
		initCmd := exec.CommandContext(ctx, "ze", "init")
		initCmd.Env = cliEnv
		initCmd.Stdin = strings.NewReader(stdinBuf.String())
		if out, initErr := initCmd.CombinedOutput(); initErr != nil {
			daemon.stop()
			var tb textbuf.Buffer
			tb.Str("ze init failed: ").Str(string(out)).Str(": ").Err(initErr)
			return nil, errors.New(tb.String())
		}
	}
	cliEnv = envWith(cliEnv, "ze.ssh.password", addressGroupPassword)

	return &addressGroupURLDaemon{
		daemon:     daemon,
		workDir:    workDir,
		configPath: configPath,
		sshPort:    sshPort,
		cliEnv:     cliEnv,
	}, nil
}

// stop terminates the owned daemon cleanly.
func (d *addressGroupURLDaemon) stop() {
	if d == nil {
		return
	}
	if d.daemon != nil {
		d.daemon.stop()
		d.daemon = nil
	}
}

// logContents returns the daemon's stderr log captured so far.
func (d *addressGroupURLDaemon) logContents() string {
	if d == nil {
		return ""
	}
	if d.daemon == nil {
		return ""
	}
	return d.daemon.contents()
}

// cli runs one operational command over SSH and retries transient early-startup
// errors up to addressGroupCLIAttempts times. Only stdout is returned so stderr
// warnings cannot corrupt JSON decoding.
func (d *addressGroupURLDaemon) cli(ctx context.Context, command string) (string, error) {
	var last string
	for attempt := range addressGroupCLIAttempts {
		attemptCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		cmd := exec.CommandContext(attemptCtx, "ze", "cli", "--user", addressGroupUser, "-c", command) //nolint:gosec // fixture controls command
		cmd.Env = d.cliEnv
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		cancel()
		if runErr == nil {
			return stdout.String(), nil
		}
		var tb textbuf.Buffer
		tb.Str("attempt ").Int(int64(attempt)).Str(": stdout=").Str(stdout.String()).
			Str(" stderr=").Str(stderr.String()).Str(": ").Err(runErr)
		last = tb.String()
		if !sleepContext(ctx, 100*time.Millisecond) {
			return "", ctx.Err()
		}
	}
	var tb textbuf.Buffer
	tb.Str("ze cli ").Quoted(command).Str(" never succeeded: ").Str(last)
	return "", errors.New(tb.String())
}

// cliOnce executes one operational command over SSH once without retrying.
// On success it returns stdout only so stderr warnings cannot corrupt JSON
// decoding; on error it returns combined stdout and stderr for failure assertions.
func (d *addressGroupURLDaemon) cliOnce(ctx context.Context, command string) (string, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(attemptCtx, "ze", "cli", "--user", addressGroupUser, "-c", command) //nolint:gosec // fixture controls command
	cmd.Env = d.cliEnv
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	return stdout.String() + stderr.String(), err
}

type agReloadStatus struct {
	Generation  int64  `json:"generation"`
	LastOutcome string `json:"last-outcome"`
}

// reloadStatus reads the daemon's current reload generation and last outcome.
func (d *addressGroupURLDaemon) reloadStatus(ctx context.Context) (agReloadStatus, error) {
	raw, err := d.cli(ctx, agStatusReloadCmd)
	if err != nil {
		return agReloadStatus{}, err
	}
	var st agReloadStatus
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &st); err != nil {
		var tb textbuf.Buffer
		tb.Str("decode reload status ").Quoted(raw).Str(": ").Err(err)
		return agReloadStatus{}, errors.New(tb.String())
	}
	return st, nil
}

// reloadConfig writes newConfig over the daemon's config file, sends SIGHUP, and
// polls until reload generation advances past baseline.
func (d *addressGroupURLDaemon) reloadConfig(ctx context.Context, newConfig string) (agReloadStatus, error) {
	before, err := d.reloadStatus(ctx)
	if err != nil {
		return agReloadStatus{}, err
	}
	if err := extra1Write(d.configPath, newConfig); err != nil {
		return agReloadStatus{}, err
	}
	if d.daemon == nil {
		return agReloadStatus{}, errors.New("daemon process is not running for reload")
	}
	if d.daemon.command == nil {
		return agReloadStatus{}, errors.New("daemon process is not running for reload")
	}
	if d.daemon.command.Process == nil {
		return agReloadStatus{}, errors.New("daemon process is not running for reload")
	}
	if err := syscall.Kill(d.daemon.command.Process.Pid, syscall.SIGHUP); err != nil {
		return agReloadStatus{}, err
	}
	var after agReloadStatus
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		st, pollErr := d.reloadStatus(ctx)
		// refuse-by-default: guards Poll -- unread status cannot confirm reload completion.
		if pollErr != nil {
			return false
		}
		after = st
		return st.Generation > before.Generation
	}) {
		var tb textbuf.Buffer
		tb.Str("SIGHUP reload never advanced generation past ").Int(before.Generation).
			Str("\ndaemon log:\n").Str(d.logContents())
		return agReloadStatus{}, errors.New(tb.String())
	}
	return after, nil
}

// agShowRow mirrors the JSON row returned by `show policy address-group | json`.
type agShowRow struct {
	Name          string   `json:"name"`
	Source        string   `json:"source"`
	URL           string   `json:"url"`
	DNS           []string `json:"dns"`
	MembersIPv4   int      `json:"members-ipv4"`
	MembersIPv6   int      `json:"members-ipv6"`
	FetchedAt     string   `json:"fetched-at"`
	ValidatedAt   string   `json:"validated-at"`
	LastOutcome   string   `json:"last-outcome"`
	NextAttempt   string   `json:"next-attempt"`
	StaleSince    string   `json:"stale-since"`
	UnparsedLines int      `json:"unparsed-lines"`
}

type agShowEnvelope struct {
	Groups []agShowRow `json:"groups"`
}

// showGroups fetches and decodes `show policy address-group [<selector>] | json`.
// Bare `| json` unwraps a single-table answer to a top-level JSON array, whereas
// a piped selector (`| limit name <g> | json`) wraps `{"groups": [...], "pipe": [...]}`.
func (d *addressGroupURLDaemon) showGroups(ctx context.Context, suffix string) ([]agShowRow, string, error) {
	cmd := agShowGroupCmd + suffix + addressGroupJSONPipe
	raw, err := d.cli(ctx, cmd)
	if err != nil {
		return nil, "", err
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		var rows []agShowRow
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			var tb textbuf.Buffer
			tb.Str("decode ").Str(cmd).Str(" array response ").Quoted(raw).Str(": ").Err(err)
			return nil, raw, errors.New(tb.String())
		}
		return rows, raw, nil
	}
	var env agShowEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		var tb textbuf.Buffer
		tb.Str("decode ").Str(cmd).Str(" response ").Quoted(raw).Str(": ").Err(err)
		return nil, raw, errors.New(tb.String())
	}
	return env.Groups, raw, nil
}

// parseSSHPortArg validates a single port argument passed from a `.ci` file.
func parseSSHPortArg(args []string, index int, usage string) (string, error) {
	if len(args) <= index {
		return "", errors.New(usage)
	}
	port, err := strconv.Atoi(args[index])
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("port ").Quoted(args[index]).Str(" is not a number: ").Err(err)
		return "", errors.New(tb.String())
	}
	if port <= 0 {
		var tb textbuf.Buffer
		tb.Str("port ").Int(int64(port)).Str(" is outside 1..65535")
		return "", errors.New(tb.String())
	}
	if port > 65535 {
		var tb textbuf.Buffer
		tb.Str("port ").Int(int64(port)).Str(" is outside 1..65535")
		return "", errors.New(tb.String())
	}
	return args[index], nil
}

// addressGroupSetReadV6 reads a policy address group's IPv6 set out of nftables.
func addressGroupSetReadV6(ctx context.Context, table, group string) (string, error) {
	_, v6Set := policygroup.SetNames(group)
	return netfilterCommandOutput(ctx, "nft", "list", "set", "inet", addressGroupTablePrefix+table, v6Set)
}

// addressGroupSetV6Holds reports whether a policy address group's IPv6 nftables
// set holds address.
func addressGroupSetV6Holds(ctx context.Context, table, group, address string) bool {
	out, err := addressGroupSetReadV6(ctx, table, group)
	// refuse-by-default: guards Poll -- an unreadable IPv6 set cannot prove the prefix reached nftables.
	if err != nil {
		return false
	}
	return strings.Contains(out, address)
}

// agBaseSystemAndSSH renders the system authentication and SSH server config
// blocks shared by the URL address-group fixtures.
func agBaseSystemAndSSH(sshPort string, includeDNSStub bool) string {
	var tb textbuf.Buffer
	tb.Str("system {\n")
	if includeDNSStub {
		tb.Str("\tname-server 127.0.0.1 { source-address auto; }\n")
	}
	tb.Str("\tdns { resolv-conf-path \"\"; }\n")
	tb.Str("\tauthentication {\n")
	tb.Str("\t\tuser ").Str(addressGroupUser).Str(" {\n")
	tb.Str("\t\t\tpassword \"").Str(extra1AdminHash).Str("\";\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	tb.Str("environment {\n")
	tb.Str("\tssh {\n")
	tb.Str("\t\tenabled true;\n")
	tb.Str("\t\tserver main {\n")
	tb.Str("\t\t\tip 127.0.0.1;\n")
	tb.Str("\t\t\tport ").Str(sshPort).Str(";\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	return tb.String()
}

// agWaitTableAbsent polls nftables until the prefixed table leaves the kernel.
func agWaitTableAbsent(ctx context.Context, bareTable string) error {
	var lastErr error
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		var absent bool
		absent, lastErr = addressGroupTableAbsent(ctx, addressGroupTablePrefix+bareTable)
		// refuse-by-default: guards Poll -- an unreadable table inventory cannot prove removal.
		if lastErr != nil {
			return false
		}
		return absent
	}) {
		if lastErr != nil {
			return lastErr
		}
		var tb textbuf.Buffer
		tb.Str("table ").Str(addressGroupTablePrefix).Str(bareTable).Str(" remained in kernel")
		return errors.New(tb.String())
	}
	return nil
}
