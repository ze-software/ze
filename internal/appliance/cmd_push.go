// Design: docs/architecture/appliance/ota-push.md -- OTA push via vendored gokrazy updater

package appliance

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gokrazy/updater"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	featureZeSigned       updater.ProtocolFeature = "ze-signed"
	maxDeviceRefusalBytes int64                   = 8192
)

var errNoImagesFoundRunzeAppliance = errors.New("no images found; run `" + kernelbuilder.HostDriver + " appliance build <name>` first")

var doPushFn = doPushUpdater

func init() {
	cmdPush = runPush
}

func runPush(args []string) int {
	fs := flag.NewFlagSet("appliance push", flag.ContinueOnError)
	allFlag := fs.Bool("all", false, "Push to all appliances with device.address set")
	imageFlag := fs.String("image", "", "Specific image file to push (default: most recent)")
	parallelFlag := fs.Int("parallel", 1, "Number of concurrent pushes (with --all)")
	testbootFlag := fs.Bool("testboot", false, "Mark as test boot (auto-revert on failure)")
	noRebootFlag := fs.Bool("no-reboot", false, "Stream and switch but do not reboot")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).Str(" appliance push [options] <name>\n\n").StdErr() //nolint:errcheck // usage text
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		var examples textbuf.Buffer
		for _, example := range []string{
			exampleApplianceName,
			"--image ze-20260427-143022.img " + exampleApplianceName,
			"--testboot " + exampleApplianceName,
			"--all",
			"--all --parallel 4",
		} {
			examples.Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance push ").Str(example).Byte('\n')
		}
		examples.StdErr() //nolint:errcheck // usage text
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	opts := pushOpts{
		testboot: *testbootFlag,
		noReboot: *noRebootFlag,
	}

	if *allFlag {
		return pushAll(*imageFlag, *parallelFlag, opts)
	}

	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <name> or --all\n")
		fs.Usage()
		return exitError
	}

	return pushOne(fs.Arg(0), *imageFlag, opts)
}

type pushOpts struct {
	testboot  bool
	noReboot  bool
	statement []byte
	signature []byte
}

func pushOne(name, imageFile string, opts pushOpts) int {
	dir := getBaseDir()

	cfg, err := LoadConfig(ConfigPath(dir, name))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	if cfg.Device.Address == "" {
		fmt.Fprintf(os.Stderr, "error: device %s has no address configured\n", name)
		return exitError
	}

	var passphrase []byte
	if isEncrypted(dir, name) {
		var resolveErr error
		passphrase, _, resolveErr = ResolvePassphrase(nil)
		if resolveErr != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", resolveErr)
			return exitError
		}
		defer ZeroBytes(passphrase)
	}

	tokenPath := secretFilePath(dir, name, "update.token")
	updateToken, err := readSecret(tokenPath, passphrase)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read update token: %v\n", err)
		return exitError
	}
	defer ZeroBytes(updateToken)

	imgPath, err := resolveImagePath(dir, name, imageFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	tlsConfig, err := loadDeviceTLS(dir, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	port := cfg.Device.UpdatePort
	if port == 0 {
		port = 443
	}

	hostPort := net.JoinHostPort(cfg.Device.Address, strconv.Itoa(port))
	var tb textbuf.Buffer
	baseURL := tb.Str("https://").Str(hostPort).Byte('/').String()

	// Open the image once and use the same handle for signed statement
	// verification and streaming, so the verified bytes are exactly the bytes
	// pushed (no re-open-by-path window for the file to change in between).
	imgFile, err := os.Open(imgPath) //nolint:gosec // path validated by resolveImagePath
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: open image: %v\n", err)
		return exitError
	}
	defer imgFile.Close() //nolint:errcheck // read-only

	rawStatement, sigArmor, _, verifyErr := verifyImageStatement(AppliancePath(dir, name), name, imgPath, imgFile)
	if verifyErr != nil {
		textbuf.New().Str("error: ").Err(verifyErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	opts.statement = rawStatement
	opts.signature = sigArmor

	if err := doPushFn(baseURL, imgFile, string(updateToken), tlsConfig, opts); err != nil {
		if refusal, refused := certificateRefusal(dir, name, hostPort, err); refused {
			textbuf.New().Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return exitError
		}
		if isProtocolError(err) {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		} else {
			fmt.Fprintf(os.Stderr, "error: device %s unreachable at %s:%d\n", name, cfg.Device.Address, port)
		}
		return exitError
	}

	fmt.Fprintf(os.Stdout, "pushed %s to %s (%s:%d)\n", filepath.Base(imgPath), name, cfg.Device.Address, port) //nolint:errcheck // CLI output
	return exitOK
}

func pushAll(imageFile string, parallel int, opts pushOpts) int {
	names, code := listAddressedAppliances()
	if code != exitOK {
		return code
	}

	return runParallel(names, parallel, func(name string) int {
		fmt.Fprintf(os.Stderr, "pushing %s...\n", name)
		return pushOne(name, imageFile, opts)
	})
}

func listAddressedAppliances() ([]string, int) {
	dir := getBaseDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read %s: %v\n", dir, err)
		return nil, exitError
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == sharedDirName || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		cfg, loadErr := LoadConfig(ConfigPath(dir, e.Name()))
		if loadErr != nil {
			continue
		}
		if cfg.Device.Address != "" {
			names = append(names, e.Name())
		}
	}

	if len(names) == 0 {
		fmt.Fprintf(os.Stderr, "no appliances with device.address found in %s\n", dir)
		return nil, exitError
	}
	return names, exitOK
}

func resolveImagePath(baseDir, name, imageFile string) (string, error) {
	appDir := AppliancePath(baseDir, name)
	absAppDir, err := filepath.Abs(appDir)
	if err != nil {
		return "", fmt.Errorf("resolve appliance dir: %w", err)
	}
	realAppDir, err := filepath.EvalSymlinks(absAppDir)
	if err != nil {
		return "", fmt.Errorf("resolve appliance dir: %w", err)
	}

	if imageFile != "" {
		path := filepath.Join(appDir, imageFile)
		return resolveContainedImagePath(realAppDir, path, imageFile)
	}

	entries, err := os.ReadDir(appDir)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", appDir, err)
	}

	var images []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "ze-") && strings.HasSuffix(e.Name(), ".img") {
			images = append(images, e.Name())
		}
	}

	if len(images) == 0 {
		return "", errNoImagesFoundRunzeAppliance
	}

	slices.Sort(images)
	selected := images[len(images)-1]
	return resolveContainedImagePath(realAppDir, filepath.Join(appDir, selected), selected)
}

func resolveContainedImagePath(realAppDir, path, displayName string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve image path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", fmt.Errorf("image %s not found", displayName)
	}
	rel, err := filepath.Rel(realAppDir, realPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("image path %s escapes appliance directory", displayName)
	}
	st, err := os.Stat(realPath)
	if err != nil {
		return "", fmt.Errorf("image %s not found", displayName)
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("image %s is not a regular file", displayName)
	}
	return realPath, nil
}

func loadDeviceTLS(baseDir, name string) (*tls.Config, error) {
	certPath := filepath.Join(tLSDir(baseDir, name), "cert.pem")
	certPEM, err := os.ReadFile(certPath) //nolint:gosec // appliance trust anchor
	if err != nil {
		return nil, fmt.Errorf("read device cert: %w", err)
	}

	pool := x509.NewCertPool()
	rest := certPEM
	added := 0
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != pemBlockCertificate {
			continue
		}
		cert, parseErr := x509.ParseCertificate(block.Bytes)
		if parseErr != nil {
			return nil, fmt.Errorf("parse device cert: %w", parseErr)
		}
		pool.AddCert(cert)
		added++
	}

	if added == 0 {
		return nil, fmt.Errorf("no certificates found in %s", certPath)
	}

	return certpath.Enforce(&tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS13,
	}), nil
}

type protocolError struct{ msg string }

func (e *protocolError) Error() string { return e.msg }

func isProtocolError(err error) bool {
	var pe *protocolError
	return errors.As(err, &pe)
}

// certificateRefusal answers what to print when a push ended because the
// device's certificate was refused, and false when it ended for another reason.
// The device answered, so calling it unreachable would hide the cause.
func certificateRefusal(baseDir, name, hostPort string, err error) (refusal *opererr.Error, refused bool) {
	if _, unverified := errors.AsType[*tls.CertificateVerificationError](err); !unverified {
		return nil, false
	}
	problem := "device " + name + " at " + hostPort + " presented a certificate that was refused"
	// A certification path rule (certpath.Enforce) says which certificate is at
	// fault and how to repair it.
	if rule, ok := errors.AsType[*opererr.Error](err); ok {
		return opererr.Wrap(rule.Unwrap(), problem+": "+rule.Problem(), rule.Why(), rule.Fix()), true
	}
	// The certificate is a file of the device's root filesystem (writeGokUpdate),
	// so only an image replaces it, and a push needs it to verify first.
	reinstall := "install the device again from an image built after `" + kernelbuilder.HostDriver + " appliance replace-cert " + name + "`"
	if invalid, ok := errors.AsType[x509.CertificateInvalidError](err); ok && invalid.Reason == x509.Expired {
		// crypto/x509 answers Expired for a certificate that is not valid yet too.
		if invalid.Cert != nil && time.Now().Before(invalid.Cert.NotBefore) {
			return opererr.Wrap(err, problem,
				"the update token is sent only to a device whose certificate is valid now, and the clock of this host reads earlier than the date the certificate starts",
				"set the clock of this host to the current date and time"), true
		}
		return opererr.Wrap(err, problem,
			"the update token is sent only to a device whose certificate is valid now, and a new certificate reaches the device only in its image",
			reinstall), true
	}
	if mismatch, ok := errors.AsType[x509.HostnameError](err); ok {
		// The device chose these names and nothing has verified them, so they are
		// printed quoted, and the error of crypto/x509, which holds them raw, is not.
		if names := certificateNames(mismatch.Certificate); names != "" {
			return opererr.New(problem,
				"the update token is sent only to a device whose certificate names the address in device.address, and this one names "+names,
				"set device.address in "+ConfigPath(baseDir, name)+" to an address the device's certificate names"), true
		}
	}
	// crypto/x509 checks the name before the authority, so this certificate does
	// name device.address, and changing that address would not help.
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		certPath := filepath.Join(tLSDir(baseDir, name), "cert.pem")
		return opererr.Wrap(err, problem,
			"the update token is sent only to a device whose certificate was issued by an authority in "+certPath+
				", and the device's image was built with a certificate from another one",
			"add the CA certificate that issued the device's certificate to "+certPath), true
	}
	return opererr.Wrap(err, problem,
		"the update token is sent only to a device whose certificate verifies, and a new certificate reaches the device only in its image",
		reinstall), true
}

// certificateNamesMax bounds the names one refusal prints.
const certificateNamesMax = 8

// certificateNames lists the host names and addresses cert was issued for, each
// quoted, and answers "" for a certificate that names none.
func certificateNames(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	names := slices.Clone(cert.DNSNames)
	for _, address := range cert.IPAddresses {
		names = append(names, address.String())
	}
	var list textbuf.Buffer
	for i, name := range names {
		if i == certificateNamesMax {
			list.Str(" and others")
			break
		}
		if i > 0 {
			list.Str(", ")
		}
		list.Quoted(name)
	}
	return list.String()
}

// authTransport injects HTTP basic auth on every request so that the updater
// library's internal requests (feature probe, stream, switch, reboot) all
// carry the update token.
type authTransport struct {
	base  http.RoundTripper
	token string
}

func (a *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// http.RoundTripper must not modify the request it receives. Clone before
	// injecting auth so a retried or redirected request keeps a clean original.
	req = req.Clone(req.Context())
	req.SetBasicAuth("gokrazy", a.token)
	return a.base.RoundTrip(req) //nolint:wrapcheck // pass through
}

func doPushUpdater(baseURL string, img *os.File, updateToken string, tlsConfig *tls.Config, opts pushOpts) error {
	image, err := readPushImage(img)
	if err != nil {
		return &protocolError{msg: "invalid appliance image: " + err.Error() + "; rebuild it with " + kernelbuilder.HostDriver + " appliance build <name>"}
	}
	tr := network.CloneDefaultHTTPTransport()
	tr.TLSClientConfig = tlsConfig
	defer tr.CloseIdleConnections()
	transport := &authTransport{
		base:  tr,
		token: updateToken,
	}
	client := &http.Client{Transport: transport, CheckRedirect: refusePushRedirect}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	target, err := updater.NewTarget(ctx, baseURL, client)
	if err != nil {
		return err
	}

	if target.Supports(featureZeSigned) {
		if err := sendDeviceStatement(ctx, client, baseURL, opts.statement, opts.signature); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(os.Stderr, opererr.New(
			"WARNING: this device does not verify image signatures; this push installs a signed image that enables verification",
			"the device's /update/features did not advertise ze-signed",
			"re-run ze appliance push after this update boots, or verify with ze doctor on the device",
		).Error()) //nolint:errcheck // CLI transition warning (AC-21)
	}

	fmt.Fprintf(os.Stderr, "streaming root image...\n")
	if err := target.StreamTo(ctx, "root", image.root); err != nil {
		return mapUpdaterError(err)
	}

	// bootonly rewrites both kernel command-line files using the running
	// device's active PARTUUID. This MUST precede Switch or Testboot: the
	// freshly built image has its own disk identities and always boots root A.
	fmt.Fprintln(os.Stderr, "streaming boot image...") //nolint:errcheck // CLI progress.
	if err := target.StreamTo(ctx, "bootonly", image.boot); err != nil {
		return mapUpdaterError(err)
	}
	// Boot code carries the kernel/cmdline LBAs from the new FAT layout. The
	// disk signature, partition table and GPT MUST remain the device's own.
	fmt.Fprintln(os.Stderr, "streaming boot code...") //nolint:errcheck // CLI progress.
	if err := target.StreamTo(ctx, "mbr", image.mbr); err != nil {
		return mapUpdaterError(err)
	}

	if opts.testboot {
		fmt.Fprintf(os.Stderr, "marking testboot...\n")
		if err := target.Testboot(ctx); err != nil {
			return mapUpdaterError(err)
		}
	} else {
		fmt.Fprintf(os.Stderr, "switching active partition...\n")
		if err := target.Switch(ctx); err != nil {
			return mapUpdaterError(err)
		}
	}

	if !opts.noReboot {
		fmt.Fprintf(os.Stderr, "rebooting...\n")
		if err := target.Reboot(ctx); err != nil {
			return mapUpdaterError(err)
		}
	}

	return nil
}

func refusePushRedirect(_ *http.Request, _ []*http.Request) error {
	// The update credential MUST NOT be forwarded to a redirected endpoint.
	return http.ErrUseLastResponse
}

func sendDeviceStatement(ctx context.Context, client *http.Client, baseURL string, rawStatement, sigArmor []byte) error {
	if len(rawStatement) == 0 {
		return &protocolError{msg: "signed image statement is missing; sign the image before pushing to a verifying device"}
	}
	if len(sigArmor) == 0 {
		return &protocolError{msg: "signed image signature is missing; sign the image before pushing to a verifying device"}
	}

	body, err := json.Marshal(struct {
		Statement string `json:"statement"`
		Signature string `json:"signature"`
	}{
		Statement: base64.StdEncoding.EncodeToString(rawStatement),
		Signature: string(sigArmor),
	})
	if err != nil {
		return fmt.Errorf("encode device statement payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, baseURL+"update/ze-statement", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build statement request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // response body close

	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return &protocolError{msg: "device rejected update (401 Unauthorized)"}
	}
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxDeviceRefusalBytes))
	detail := strings.TrimSpace(string(respBody))
	if detail != "" {
		return &protocolError{msg: "device refused image statement (" + resp.Status + "): " + detail}
	}
	return &protocolError{msg: "device refused image statement (" + resp.Status + ")"}
}

func mapUpdaterError(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "401") || strings.Contains(msg, "Unauthorized") {
		return &protocolError{msg: "device rejected update (401 Unauthorized)"}
	}
	if strings.Contains(msg, "unexpected HTTP status") {
		return &protocolError{msg: msg}
	}
	return err
}
