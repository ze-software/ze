// Design: docs/architecture/appliance/builder.md -- appliance init wizard

package appliance

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	updateTokenBytes = 32
	secretsDirPerm   = 0o700
	sshPasswordKey   = "ze.appliance.ssh.password" //nolint:gosec // env var key name

	initCommand = "init"

	// The options of init that runInit reads by name as well as by value.
	initFlagBatch            = "batch"
	initFlagCert             = "cert"
	initFlagConfig           = "config"
	initFlagHub              = "hub"
	initFlagKey              = "key"
	initFlagManaged          = "managed"
	initFlagModel            = "model"
	initFlagSystemNameServer = "system-name-server"

	envKeySystemNameServer = "ze.system.name-server"
)

var _ = env.MustRegister(env.EnvEntry{
	Key: sshPasswordKey, Type: envTypeString,
	Description: "SSH password for appliance init/passwd (CI only)",
})

func init() {
	cmdInit = runInit
}

func runInit(args []string) int {
	fs := flag.NewFlagSet("appliance init", flag.ContinueOnError)
	configFile := fs.String(initFlagConfig, "", "Read pre-filled JSON config instead of prompting")
	certFile := fs.String(initFlagCert, "", "Path to CA-signed certificate (PEM)")
	keyFile := fs.String(initFlagKey, "", "Path to CA-signed private key (PEM)")
	managedFlag := fs.Bool(initFlagManaged, false, "Enable managed (fleet) mode")
	hubFlag := fs.String(initFlagHub, "", "Managed hub address host:port (requires --managed)")
	systemNameServerFlag := fs.String(initFlagSystemNameServer, "", "First-start DNS server IP for managed mode (e.g. \"192.0.2.53 source-address auto\")")
	batchFile := fs.String(initFlagBatch, "", "Batch init from JSON manifest (array of entries); takes no other option and no name")
	// The flag package would read a backquoted command as the value's name.
	modelFlag := fs.String(initFlagModel, "", "Hardware model of the box; 'appliance model list' prints the names")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).Str(" appliance init [options] <name>\n\n").StdErr() //nolint:errcheck // usage text
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		var examples textbuf.Buffer
		for _, example := range []string{
			exampleApplianceName,
			"--model <model> " + exampleApplianceName,
			"--config input.json " + exampleApplianceName,
			"--cert ca.pem --key ca.key " + exampleApplianceName,
			"--batch manifest.json",
		} {
			examples.Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance init ").Str(example).Byte('\n')
		}
		examples.StdErr() //nolint:errcheck // usage text
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	given := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })

	if given[initFlagBatch] {
		if *batchFile == "" {
			return refuseModel(opererr.New(
				"The option --batch names no manifest",
				"A batch creates the appliances its manifest lists, so "+initYieldsNothing+". Give the path of the JSON manifest",
				operatorCommand(initCommand, "--help"),
			))
		}
		if refusal := checkBatchAlone(fs, *batchFile); refusal != nil {
			return refuseModel(refusal)
		}
		return runBatchInit(*batchFile)
	}

	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <name>\n")
		fs.Usage()
		return exitError
	}

	if refusal := checkInitWords(fs); refusal != nil {
		return refuseModel(refusal)
	}

	if err := checkTLSFlags(*certFile, *keyFile); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	name := fs.Arg(0)
	dir := getBaseDir()
	appDir := AppliancePath(dir, name)

	if _, err := os.Stat(appDir); err == nil {
		fmt.Fprintf(os.Stderr, "error: appliance %q already exists at %s\n", name, appDir)
		return exitError
	}

	model := initModel{given: given[initFlagModel], name: *modelFlag}
	if model.given && model.name == "" {
		return refuseModel(opererr.New(
			"The option --model names no hardware model",
			"An appliance created without one would be "+genericModelName+", so "+initYieldsNothing+". Give one of the names the next command prints",
			modelListCommand,
		))
	}

	pw, owned := openPromptWriter()
	if owned {
		defer pw.Close() //nolint:errcheck // prompt tty close
	}

	words := append(givenOptions(fs, initFlagCert, initFlagConfig, initFlagKey), fs.Args()...)
	use := modelUse{configPath: *configFile, command: operatorCommand(initCommand, words...), outcome: initYieldsNothing}

	var cfg applianceConfig
	if *configFile == "" {
		cfg = DefaultConfig(name)
		cfg.Managed = *managedFlag
		if err := model.replaceDefaults(&cfg); err != nil {
			return reportInitRefusal(err, use)
		}
		if err := promptConfig(&cfg, os.Stdin, pw); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitError
		}
	} else {
		loaded, err := LoadConfig(*configFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitError
		}
		cfg = *loaded
		cfg.Identity.Name = name
		if cfg.Identity.Hostname == "" {
			cfg.Identity.Hostname = name
		}
		// A false in the file is what init writes into every unmanaged config,
		// so it is no choice against the option.
		if given[initFlagManaged] {
			cfg.Managed = *managedFlag
		}
		if refusal := model.checkAgainstFile(&cfg, fs, use); refusal != nil {
			return refuseModel(refusal)
		}
		lookup := use
		if cfg.Image.Model == "" {
			lookup.configPath = "" // The name is the option's, not the file's.
		}
		if err := model.fillConfig(&cfg); err != nil {
			return reportInitRefusal(err, lookup)
		}
	}

	if given[initFlagHub] {
		cfg.ManagedHub = strings.TrimSpace(*hubFlag)
	}
	if given[initFlagSystemNameServer] {
		cfg.SystemNameServer = strings.TrimSpace(*systemNameServerFlag)
	}
	if cfg.Managed {
		dnsSpec := resolveApplianceSystemNameServer(*systemNameServerFlag, cfg.SystemNameServer)
		if dnsSpec != "" {
			specs, parseErr := network.ParseNameServerSpecs(dnsSpec)
			if parseErr != nil {
				return refuseModel(opererr.Wrap(
					parseErr,
					"invalid --system-name-server",
					"a first-start DNS server must be an IP address, not a hostname",
					kernelbuilder.HostDriver+" appliance init --managed --hub <host:port> --system-name-server \"192.0.2.53 source-address auto\" "+name,
				))
			}
			cfg.SystemNameServer = network.FormatNameServerSpecs(specs)
		}
	} else {
		if given[initFlagHub] {
			return refuseModel(opererr.New(
				"--hub requires --managed",
				"a managed hub address applies only in managed mode",
				kernelbuilder.HostDriver+" appliance init --managed --hub "+cfg.ManagedHub+" "+name,
			))
		}
		if given[initFlagSystemNameServer] {
			return refuseModel(opererr.New(
				"--system-name-server requires --managed",
				"a first-start DNS server applies only in managed mode",
				kernelbuilder.HostDriver+" appliance init --managed --hub <host:port> --system-name-server \"192.0.2.53 source-address auto\" "+name,
			))
		}
	}

	if err := cfg.Validate(); err != nil {
		return reportInitRefusal(err, use)
	}
	cfg.reportOtherModels()

	if err := os.MkdirAll(tLSDir(dir, name), secretsDirPerm); err != nil {
		fmt.Fprintf(os.Stderr, "error: create directories: %v\n", err)
		return exitError
	}
	if err := os.Chmod(SecretsDir(dir, name), secretsDirPerm); err != nil { //nolint:gosec // G302: 0700 is owner-only directory access; traversal requires the execute bit.
		fmt.Fprintf(os.Stderr, "error: chmod secrets: %v\n", err)
		return exitError
	}

	initFailed := true
	defer func() {
		if initFailed {
			os.RemoveAll(appDir) //nolint:errcheck // best-effort cleanup of partial init
		}
	}()

	password := readPasswordValue(&cfg, pw)
	if password == "" {
		fmt.Fprintf(os.Stderr, "error: password is required\n")
		return exitError
	}

	passphrase := readPassphraseForInit(pw)

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: hash password: %v\n", err)
		return exitError
	}

	if err := WriteSecret(
		secretFilePath(dir, name, "password.hash"),
		hashedPassword, passphrase,
	); err != nil {
		fmt.Fprintf(os.Stderr, "error: write password hash: %v\n", err)
		return exitError
	}

	if err := writeTLSSecrets(dir, name, &cfg, *certFile, *keyFile, passphrase); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	token := make([]byte, updateTokenBytes)
	if _, err := io.ReadFull(rand.Reader, token); err != nil {
		fmt.Fprintf(os.Stderr, "error: generate update token: %v\n", err)
		return exitError
	}
	encoded := []byte(base64.StdEncoding.EncodeToString(token))
	if err := WriteSecret(
		secretFilePath(dir, name, "update.token"),
		encoded, passphrase,
	); err != nil {
		fmt.Fprintf(os.Stderr, "error: write update token: %v\n", err)
		return exitError
	}

	if _, err := generateInstanceSigningKey(dir, name, passphrase, false); err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	if len(cfg.Credentials.SSHAuthorizedKeys) > 0 {
		var sb textbuf.Buffer
		for _, k := range cfg.Credentials.SSHAuthorizedKeys {
			sb.Str(k).Byte('\n')
		}
		authKeysPath := secretFilePath(dir, name, "authorized_keys")
		if err := os.WriteFile(authKeysPath, sb.Bytes(), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "error: write authorized_keys: %v\n", err)
			return exitError
		}
	}

	if len(passphrase) > 0 {
		if err := writeEncryptedMarker(dir, name); err != nil {
			fmt.Fprintf(os.Stderr, "error: write encryption marker: %v\n", err)
			return exitError
		}
	}

	if err := saveConfig(ConfigPath(dir, name), &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	ZeroBytes(passphrase)
	initFailed = false
	fmt.Printf("initialized appliance %q at %s\n", name, appDir)
	return exitOK
}

// reportInitRefusal prints why init creates no appliance. Validate names the
// field. With --config the field lives in the file the operator passed, so the
// refusal names that file to edit.
func reportInitRefusal(err error, use modelUse) int {
	if refusal, isModel := modelRefusal(err, use); isModel {
		return refuseModel(refusal)
	}
	if refusal, isOper := errors.AsType[*opererr.Error](err); isOper {
		return refuseModel(refusal)
	}
	if use.configPath != "" {
		err = fmt.Errorf("%s: %w", use.configPath, err)
	}
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	return exitError
}

// resolveApplianceSystemNameServer resolves the first-start DNS server spec for
// a managed appliance with precedence: command flag > appliance config > global
// CLI --system-name-server > ze.system.name-server / ZE_SYSTEM_NAME_SERVER env.
func resolveApplianceSystemNameServer(flagVal, cfgVal string) string {
	if trimmed := strings.TrimSpace(flagVal); trimmed != "" {
		return trimmed
	}
	if trimmed := strings.TrimSpace(cfgVal); trimmed != "" {
		return trimmed
	}
	target := env.Normalize(envKeySystemNameServer)
	for _, entry := range env.CLIOverrideEntries() {
		if env.Normalize(entry.Name) == target {
			if trimmed := strings.TrimSpace(entry.Value); trimmed != "" {
				return trimmed
			}
		}
	}
	return strings.TrimSpace(env.LookupIn(env.StartupEnviron(), envKeySystemNameServer))
}

// checkInitWords refuses anything after the name. The flag package stops at the
// first word that is no option, so `init lab --model X` would create a generic
// appliance and say nothing of the model.
//
// The last line is the command with the options in front when the words can be
// read in one way only, and the help of init when they cannot. The words are
// read into fs, so the command must end with the refusal.
func checkInitWords(fs *flag.FlagSet) *opererr.Error {
	if fs.NArg() == 1 {
		return nil
	}
	name, rest := fs.Arg(0), fs.Args()[1:]

	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	fix := operatorCommand(initCommand, "--help")
	err := fs.Parse(rest)
	// `--managed false lab` leaves a value where the name goes.
	_, notBool := strconv.ParseBool(name)
	batch := false
	fs.Visit(func(f *flag.Flag) { batch = batch || f.Name == initFlagBatch })
	if err == nil && fs.NArg() == 0 && notBool != nil && !batch {
		fix = operatorCommand(initCommand, append(givenOptions(fs, initFlagCert, initFlagConfig, initFlagKey), name)...)
	}
	return opererr.New(
		"The command init takes one name, and got more after "+strconv.Quote(name)+": "+strings.Join(rest, " "),
		"Every option goes before the name. One after it would be ignored, so "+initYieldsNothing,
		fix,
	)
}

// checkBatchAlone refuses an option or a name beside --batch: a batch entry has
// no field for it, so the run would drop it.
func checkBatchAlone(fs *flag.FlagSet, manifest string) *opererr.Error {
	var beside []string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != initFlagBatch {
			beside = append(beside, "--"+f.Name)
		}
	})
	for _, name := range fs.Args() {
		beside = append(beside, strconv.Quote(name))
	}
	if len(beside) == 0 {
		return nil
	}
	return opererr.New(
		"The option --batch takes no other option and no name, and got "+strings.Join(beside, ", "),
		"A batch entry carries no such field, so "+initYieldsNothing+
			". Create an appliance that needs one with its own init, and run the batch alone",
		operatorCommand(initCommand, "--"+initFlagBatch, absoluteFile(manifest)),
	)
}

// initModel is the --model option of one init.
type initModel struct {
	given bool
	name  string
}

// replaceDefaults puts the model into a config made by DefaultConfig. The
// operator chose neither its architecture nor its kernel profile, so the
// model's architecture replaces the first, and the second is emptied for the
// commands that read the model's (installerKernelProfile).
func (m initModel) replaceDefaults(cfg *applianceConfig) error {
	if !m.given {
		return nil
	}
	cfg.Image.Model = m.name
	cfg.Image.KernelProfile = ""
	if err := cfg.resolveModel(); err != nil {
		return err
	}
	if cfg.model != nil {
		cfg.Image.Arch = cfg.model.arch
	}
	return nil
}

// checkAgainstFile refuses a model that is not the one the --config file states.
// fs holds the options of the run, for the command without --model.
func (m initModel) checkAgainstFile(cfg *applianceConfig, fs *flag.FlagSet, use modelUse) *opererr.Error {
	if !m.given {
		return nil
	}
	if cfg.Image.Model == "" {
		return nil
	}
	if cfg.Image.Model == m.name {
		return nil
	}
	words := givenOptions(fs, initFlagCert, initFlagConfig, initFlagKey)
	at := slices.Index(words, "--"+initFlagModel)
	words = append(slices.Delete(words, at, at+2), fs.Args()...)
	return opererr.New(
		use.where(fieldImageModel)+"The file names hardware model "+quoteStated(cfg.Image.Model)+", and --model names "+quoteStated(m.name),
		"An appliance is for one box, so "+initYieldsNothing+
			". Run the command without --model to keep the file's, or edit "+fieldImageModel+" in that file",
		operatorCommand(initCommand, words...),
	)
}

// fillConfig puts the model and its architecture into a config read from a
// file, each only where the file leaves it out. The decoder reads a key left
// out as an empty string, so the two count as the same.
func (m initModel) fillConfig(cfg *applianceConfig) error {
	if cfg.Image.Model == "" {
		cfg.Image.Model = m.name
	}
	if err := cfg.resolveModel(); err != nil {
		return err
	}
	if cfg.model == nil {
		return nil
	}
	if cfg.Image.Arch == "" {
		cfg.Image.Arch = cfg.model.arch
	}
	return nil
}

func secretFilePath(baseDir, name, file string) string {
	var tb textbuf.Buffer
	return tb.Str(SecretsDir(baseDir, name)).Byte('/').Str(file).String()
}

func promptConfig(cfg *applianceConfig, r io.Reader, w io.Writer) error {
	if !isTerminal(os.Stdin) {
		return nil
	}
	scanner := bufio.NewScanner(r)

	if v := prompt(scanner, w, fmt.Sprintf("SSH username [%s]: ", cfg.Credentials.Username)); v != "" {
		cfg.Credentials.Username = v
	}
	if v := prompt(scanner, w, fmt.Sprintf("SSH listen address [%s:%s]: ", cfg.SSH.Host, cfg.SSH.Port)); v != "" {
		cfg.SSH.Host = v
	}
	if v := prompt(scanner, w, fmt.Sprintf("TLS certificate hostname (e.g. router.local) [%s]: ", cfg.TLS.CertName)); v != "" {
		cfg.TLS.CertName = v
	}
	if v := prompt(scanner, w, fmt.Sprintf("Hostname [%s]: ", cfg.Identity.Hostname)); v != "" {
		cfg.Identity.Hostname = v
	}

	return scanner.Err()
}

func prompt(scanner *bufio.Scanner, w io.Writer, text string) string {
	if w != nil {
		fmt.Fprint(w, text) //nolint:errcheck // interactive prompt
	}
	if scanner.Scan() {
		return scanner.Text()
	}
	return ""
}

func readPasswordValue(_ *applianceConfig, pw io.Writer) string {
	if envPass := env.Get(sshPasswordKey); envPass != "" {
		fmt.Fprintf(os.Stderr, "WARNING: password from environment variable\n")
		return envPass
	}
	if !isTerminal(os.Stdin) {
		return ""
	}
	fmt.Fprint(pw, "SSH password: ") //nolint:errcheck // interactive prompt
	pass, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(pw) //nolint:errcheck // newline after hidden input
	if err != nil {
		return ""
	}
	return string(pass)
}

func readPassphraseForInit(pw io.Writer) []byte {
	if !isTerminal(os.Stdin) {
		if envPass := env.Get(passphraseKey); envPass != "" {
			fmt.Fprintf(os.Stderr, "WARNING: passphrase from environment variable (not recommended for production)\n")
			return []byte(envPass)
		}
		return nil
	}
	fmt.Fprint(pw, "Encryption passphrase (empty for no encryption): ") //nolint:errcheck // interactive prompt
	pass, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(pw) //nolint:errcheck // newline after hidden input
	if err != nil || len(pass) == 0 {
		return nil
	}
	return pass
}

// writeTLSSecrets resolves the appliance's TLS material and stores it. It is
// the one write path for cert.pem and key.pem: initialization and
// `ze appliance replace-cert` both reach the files through here, so both get
// the same validation and the same restore on failure (cmd_cert.go).
//
// Operator-supplied material is validated before either file is touched. The
// key buffer is zeroed once the write is done, as the passphrase already is.
//
// With no operator material, the appliance issues its own certificate from its
// own certificate authority (ca.go), and cert.pem then holds the leaf followed
// by the root. Operator-supplied material is stored exactly as it arrives, so
// an appliance given a certificate from an external authority grows no local
// one.
func writeTLSSecrets(baseDir, name string, cfg *applianceConfig, certFile, keyFile string, passphrase []byte) error {
	var tb textbuf.Buffer
	certPath := tb.Str(tLSDir(baseDir, name)).Str("/cert.pem").String()
	keyPath := tb.Reset().Str(tLSDir(baseDir, name)).Str("/key.pem").String()

	if err := checkTLSFlags(certFile, keyFile); err != nil {
		return err
	}

	if certFile != "" {
		certData, err := cliio.ReadFile(certFile) // "-" reads stdin
		if err != nil {
			return fmt.Errorf("read cert %s: %w", certFile, err)
		}
		keyData, err := cliio.ReadFile(keyFile) // "-" reads stdin (once; a second "-" fails closed)
		if err != nil {
			return fmt.Errorf("read key %s: %w", keyFile, err)
		}
		defer ZeroBytes(keyData)
		if err := validateTLSPair(certData, keyData, certFile, keyFile); err != nil {
			return err
		}
		return writeTLSPair(certPath, keyPath, certData, keyData, passphrase)
	}

	certPEM, keyPEM, err := issueWebLeaf(baseDir, name, cfg, passphrase)
	if err != nil {
		return err
	}
	defer ZeroBytes(keyPEM)
	if err := validateTLSPair(certPEM, keyPEM, "the generated certificate", "the generated key"); err != nil {
		return err
	}
	return writeTLSPair(certPath, keyPath, certPEM, keyPEM, passphrase)
}

func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

// openPromptWriter opens /dev/tty for prompt output, bypassing any
// stdout/stderr redirection. Falls back to stderr when unavailable.
func openPromptWriter() (io.WriteCloser, bool) {
	f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return os.Stderr, false
	}
	return f, true
}

type batchEntry struct {
	Name              string   `json:"name"`
	Hostname          string   `json:"hostname"`
	Password          string   `json:"password"` //nolint:gosec // manifest input, not stored
	DeviceAddress     string   `json:"device.address"`
	SSHAuthorizedKeys []string `json:"ssh-authorized-keys"`
}

func runBatchInit(manifestPath string) int {
	data, err := cliio.ReadFile(manifestPath) // "-" reads stdin
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read manifest: %v\n", err)
		return exitError
	}

	var entries []batchEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		fmt.Fprintf(os.Stderr, "error: parse manifest: %v\n", err)
		return exitError
	}

	if len(entries) == 0 {
		fmt.Fprintf(os.Stderr, "error: manifest is empty\n")
		return exitError
	}

	dir := getBaseDir()

	pw, owned := openPromptWriter()
	if owned {
		defer pw.Close() //nolint:errcheck // prompt tty close
	}
	passphrase := readPassphraseForInit(pw)

	succeeded, failed := 0, 0
	for _, entry := range entries {
		if entry.Name == "" {
			fmt.Fprintf(os.Stderr, "error: manifest entry missing name\n")
			failed++
			continue
		}

		password := entry.Password
		if password == "generate" {
			genBytes := make([]byte, 24)
			if _, randErr := io.ReadFull(rand.Reader, genBytes); randErr != nil {
				fmt.Fprintf(os.Stderr, "error: generate password for %s: %v\n", entry.Name, randErr)
				failed++
				continue
			}
			password = base64.StdEncoding.EncodeToString(genBytes)
			fmt.Printf("%s: %s\n", entry.Name, password)
		}

		if password == "" {
			envPass := env.Get(sshPasswordKey)
			if envPass == "" {
				fmt.Fprintf(os.Stderr, "error: no password for %s (set password field or %s env var)\n", entry.Name, sshPasswordKey)
				failed++
				continue
			}
			password = envPass
		}

		if code := initOneFromBatch(dir, entry, password, passphrase); code == exitOK {
			succeeded++
		} else {
			fmt.Fprintf(os.Stderr, "FAILED: %s\n", entry.Name)
			failed++
		}
	}

	ZeroBytes(passphrase)
	fmt.Printf("%d succeeded, %d failed\n", succeeded, failed)
	if failed > 0 {
		return exitError
	}
	return exitOK
}

func initOneFromBatch(dir string, entry batchEntry, password string, passphrase []byte) int {
	name := entry.Name
	appDir := AppliancePath(dir, name)

	if _, err := os.Stat(appDir); err == nil {
		fmt.Fprintf(os.Stderr, "error: appliance %q already exists\n", name)
		return exitError
	}

	cfg := DefaultConfig(name)
	if entry.Hostname != "" {
		cfg.Identity.Hostname = entry.Hostname
	}
	if entry.DeviceAddress != "" {
		cfg.Device.Address = entry.DeviceAddress
	}
	if len(entry.SSHAuthorizedKeys) > 0 {
		cfg.Credentials.SSHAuthorizedKeys = entry.SSHAuthorizedKeys
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s: %v\n", name, err)
		return exitError
	}

	if err := os.MkdirAll(tLSDir(dir, name), secretsDirPerm); err != nil {
		fmt.Fprintf(os.Stderr, "error: create directories for %s: %v\n", name, err)
		return exitError
	}
	if err := os.Chmod(SecretsDir(dir, name), secretsDirPerm); err != nil { //nolint:gosec // G302: 0700 is owner-only directory access; traversal requires the execute bit.
		fmt.Fprintf(os.Stderr, "error: chmod secrets for %s: %v\n", name, err)
		return exitError
	}

	initFailed := true
	defer func() {
		if initFailed {
			os.RemoveAll(appDir) //nolint:errcheck // best-effort cleanup
		}
	}()

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: hash password for %s: %v\n", name, err)
		return exitError
	}

	if err := WriteSecret(secretFilePath(dir, name, "password.hash"), hashedPassword, passphrase); err != nil {
		fmt.Fprintf(os.Stderr, "error: write password hash for %s: %v\n", name, err)
		return exitError
	}

	if err := writeTLSSecrets(dir, name, &cfg, "", "", passphrase); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s: %v\n", name, err)
		return exitError
	}

	token := make([]byte, updateTokenBytes)
	if _, err := io.ReadFull(rand.Reader, token); err != nil {
		fmt.Fprintf(os.Stderr, "error: generate update token for %s: %v\n", name, err)
		return exitError
	}
	encoded := []byte(base64.StdEncoding.EncodeToString(token))
	if err := WriteSecret(secretFilePath(dir, name, "update.token"), encoded, passphrase); err != nil {
		fmt.Fprintf(os.Stderr, "error: write update token for %s: %v\n", name, err)
		return exitError
	}

	if _, err := generateInstanceSigningKey(dir, name, passphrase, false); err != nil {
		textbuf.New().Str("error: ").Str(name).Str(": ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	if len(cfg.Credentials.SSHAuthorizedKeys) > 0 {
		var sb textbuf.Buffer
		for _, k := range cfg.Credentials.SSHAuthorizedKeys {
			sb.Str(k).Byte('\n')
		}
		authKeysPath := secretFilePath(dir, name, "authorized_keys")
		if err := os.WriteFile(authKeysPath, sb.Bytes(), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "error: write authorized_keys for %s: %v\n", name, err)
			return exitError
		}
	}

	if len(passphrase) > 0 {
		if err := writeEncryptedMarker(dir, name); err != nil {
			fmt.Fprintf(os.Stderr, "error: write encryption marker for %s: %v\n", name, err)
			return exitError
		}
	}

	if err := saveConfig(ConfigPath(dir, name), &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s: %v\n", name, err)
		return exitError
	}

	initFailed = false
	fmt.Fprintf(os.Stderr, "initialized appliance %q\n", name)
	return exitOK
}
