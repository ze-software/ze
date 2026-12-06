// Design: docs/features/interfaces.md -- noninteractive loopback bootstrap for ze init --automatic
// Related: main.go -- flag parsing and interactive/import bootstrap profiles

package init

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	automaticUser         = "admin"
	automaticServiceUser  = "ze"
	automaticManagedFalse = "false"
	automaticEntropyBytes = 32
	automaticCrashDir     = "crash"
	automaticHostKeyFile  = "ssh_host_ed25519_key"
	automaticLockFile     = "database.lock"
	automaticRestartFile  = "database.gr-state"
	automaticStagePrefix  = "database.init-tmp-"
	automaticCmdFix       = "ze init " + flagAutomatic
	automaticFixRmPrefix  = "rm "
	automaticFixChmod     = "chmod "
	automaticFixChmodDir  = "chmod 0700 "
	automaticFixDoctor    = "ze doctor"
	automaticFixInitForce = "ze init --force"
	automaticFixValidate  = "ze config validate"
	automaticWhySafeState = flagAutomatic + " validates existing store permissions and leaves unsafe directories or files untouched"
	automaticWhyConfig    = flagAutomatic + " requires a readable active configuration under file/active/*.conf that parses cleanly"
	automaticWhyCreds     = flagAutomatic + " requires valid SSH and local admin credentials in the existing store"
)

var (
	// automaticRandReader supplies the exact 32-byte credential secret.
	// A test replaces it to prove refusal on short or failing reads.
	automaticRandReader io.Reader = rand.Reader

	// automaticCreatePopulated publishes the atomic zefs database tree.
	// A test replaces it to prove cleanup on publication failures.
	automaticCreatePopulated = storage.CreatePopulated

	// automaticReadConfig validates generated and existing configs without
	// publishing environment settings into this process.
	automaticReadConfig = config.ReadConfig

	// automaticChmod enforces restrictive permissions on newly created paths.
	automaticChmod = os.Chmod

	// automaticGeteuid returns the invoking effective user ID.
	// A test replaces it to verify root and non-root ownership rules.
	automaticGeteuid = os.Geteuid

	// automaticLookupZeUID resolves the ze service account UID when present.
	// A test replaces it to exercise service-owned directories offline.
	automaticLookupZeUID = lookupZeServiceUID
)

type automaticTarget struct {
	path           string
	dirExists      bool
	populated      bool
	createdDirRoot string
	entries        []os.DirEntry
}

func runAutomaticCommand(flagSet *flag.FlagSet) int {
	if err := checkAutomaticArgs(flagSet); err != nil {
		writeAutomaticError(err)
		return 1
	}
	dir := sshclient.ResolveStoreDir("")
	if dir == "" {
		writeAutomaticError(opererr.New(
			"cannot determine the ze config directory for "+flagAutomatic,
			"neither ZE_CONFIG_DIR nor a default config path resolved to a usable location",
			"ZE_CONFIG_DIR=/etc/ze "+automaticCmdFix,
		))
		return 1
	}
	return runAutomatic(dir)
}

func checkAutomaticArgs(flagSet *flag.FlagSet) error {
	var conflicting string
	flagSet.Visit(func(f *flag.Flag) {
		if f.Name == "automatic" {
			return
		}
		if conflicting == "" {
			conflicting = f.Name
		}
	})
	if conflicting != "" {
		return opererr.New(
			flagAutomatic+" cannot be combined with --"+conflicting,
			flagAutomatic+" runs noninteractively with fixed loopback defaults, so flags that customize credentials, sources, discovery, TLS, or fleet mode conflict with it",
			automaticCmdFix,
		)
	}
	if flagSet.NArg() > 0 {
		return opererr.New(
			flagAutomatic+" accepts no positional arguments (got "+strconv.Quote(flagSet.Arg(0))+")",
			flagAutomatic+" resolves its store directory from the environment and takes no positional arguments",
			automaticCmdFix,
		)
	}
	return nil
}

func runAutomatic(dir string) int {
	state, err := inspectAutomaticTarget(dir)
	if err != nil {
		writeAutomaticError(err)
		return 1
	}
	if state.populated {
		if err := validateExistingAutomaticDir(state.path, state.entries); err != nil {
			writeAutomaticError(err)
			return 1
		}
		var out textbuf.Buffer
		out.Str("verified existing configuration in ").Str(state.path).Byte('\n').StdOut() //nolint:errcheck // status output
		return 0
	}
	if err := bootstrapAutomaticDir(state); err != nil {
		writeAutomaticError(err)
		return 1
	}
	var out textbuf.Buffer
	out.Str("initialized automatic configuration in ").Str(state.path).Byte('\n').StdOut() //nolint:errcheck // status output
	return 0
}

func writeAutomaticError(err error) {
	var out textbuf.Buffer
	out.Err(err).Byte('\n').StdErr() //nolint:errcheck // command diagnostic
}

func inspectAutomaticTarget(dir string) (automaticTarget, error) {
	if dir == "" {
		return automaticTarget{}, opererr.New(
			"config directory path is empty",
			flagAutomatic+" needs a concrete store directory path",
			"ZE_CONFIG_DIR=/etc/ze "+automaticCmdFix,
		)
	}
	if slices.Contains(strings.Split(filepath.ToSlash(dir), "/"), "..") {
		return automaticTarget{}, opererr.New(
			"config directory "+dir+" contains a '..' segment",
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	absDir, absErr := filepath.Abs(dir)
	if absErr != nil {
		return automaticTarget{}, opererr.Wrap(absErr,
			"cannot resolve config directory "+dir,
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	info, err := os.Lstat(dir)
	if err == nil {
		return inspectExistingDirEntry(dir, absDir, info)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return automaticTarget{}, opererr.Wrap(err,
			"config directory "+dir+" cannot be inspected",
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	return inspectMissingAutomaticTarget(dir, absDir)
}

func inspectExistingDirEntry(dir, absDir string, info fs.FileInfo) (automaticTarget, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		return automaticTarget{}, opererr.New(
			"config path "+dir+" is a symbolic link",
			automaticWhySafeState,
			automaticFixRmPrefix+dir,
		)
	}
	if !info.IsDir() {
		return automaticTarget{}, opererr.New(
			"config path "+dir+" is not a directory",
			automaticWhySafeState,
			automaticFixRmPrefix+dir,
		)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return automaticTarget{}, opererr.New(
			"config directory "+dir+" has permissive mode "+formatOctalPerm(info.Mode()),
			automaticWhySafeState,
			automaticFixChmodDir+dir,
		)
	}
	if info.Mode().Perm()&0o400 == 0 {
		return automaticTarget{}, opererr.New(
			"config directory "+dir+" is not readable ("+formatOctalPerm(info.Mode())+")",
			automaticWhySafeState,
			automaticFixChmodDir+dir,
		)
	}
	if err := checkUnixOwner(dir, info); err != nil {
		return automaticTarget{}, err
	}
	if err := verifyExistingAncestors(dir, absDir); err != nil {
		return automaticTarget{}, err
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		return automaticTarget{}, opererr.Wrap(readErr,
			"config directory "+dir+" cannot be listed",
			automaticWhySafeState,
			automaticFixChmodDir+dir,
		)
	}
	if len(entries) == 0 {
		return automaticTarget{
			path:      dir,
			dirExists: true,
		}, nil
	}
	if len(entries) == 1 {
		if entries[0].Name() == automaticCrashDir {
			crashPath := filepath.Join(dir, automaticCrashDir)
			crashInfo, crashErr := os.Lstat(crashPath)
			if crashErr != nil {
				return automaticTarget{}, opererr.Wrap(crashErr,
					"cannot inspect store entry "+crashPath,
					automaticWhySafeState,
					automaticCmdFix,
				)
			}
			if err := inspectCrashDir(crashPath, crashInfo); err != nil {
				return automaticTarget{}, err
			}
			return automaticTarget{
				path:      dir,
				dirExists: true,
			}, nil
		}
	}
	return automaticTarget{
		path:      dir,
		dirExists: true,
		populated: true,
		entries:   entries,
	}, nil
}

func inspectMissingAutomaticTarget(dir, absDir string) (automaticTarget, error) {
	checkPath := canonicalSystemPath(absDir)
	cur := "/"
	for part := range strings.SplitSeq(checkPath, "/") {
		if part == "" {
			continue
		}
		if part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		exists, err := inspectPathComponent(dir, cur)
		if err != nil {
			return automaticTarget{}, err
		}
		if !exists {
			return automaticTarget{
				path:           dir,
				createdDirRoot: cur,
			}, nil
		}
	}
	return automaticTarget{}, opererr.New(
		"config directory "+dir+" changed state during inspection",
		automaticWhySafeState,
		automaticCmdFix,
	)
}

func verifyExistingAncestors(dir, absDir string) error {
	checkPath := canonicalSystemPath(absDir)
	cur := "/"
	for part := range strings.SplitSeq(checkPath, "/") {
		if part == "" {
			continue
		}
		if part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		exists, err := inspectPathComponent(dir, cur)
		if err != nil {
			return err
		}
		if !exists {
			return opererr.New(
				"config path ancestor "+cur+" for "+dir+" disappeared during inspection",
				automaticWhySafeState,
				automaticCmdFix,
			)
		}
	}
	return nil
}

func inspectPathComponent(dir, cur string) (bool, error) {
	info, statErr := os.Lstat(cur)
	if errors.Is(statErr, fs.ErrNotExist) {
		return false, nil
	}
	if statErr != nil {
		return false, opererr.Wrap(statErr,
			"config path ancestor "+cur+" for "+dir+" cannot be inspected",
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	if err := validateAncestorDir(cur, info); err != nil {
		return false, err
	}
	return true, nil
}

func validateAncestorDir(cur string, info fs.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return opererr.New(
			"config path ancestor "+cur+" is a symbolic link",
			automaticWhySafeState,
			automaticFixRmPrefix+cur,
		)
	}
	if !info.IsDir() {
		return opererr.New(
			"config path ancestor "+cur+" is not a directory",
			automaticWhySafeState,
			automaticFixRmPrefix+cur,
		)
	}
	return nil
}

func canonicalSystemPath(absPath string) string {
	if runtime.GOOS != "darwin" {
		return absPath
	}
	for _, base := range []string{"/etc", "/tmp", "/var"} {
		if absPath == base {
			return "/private" + absPath
		}
		if strings.HasPrefix(absPath, base+"/") {
			return "/private" + absPath
		}
	}
	return absPath
}

func validateExistingAutomaticDir(dir string, entries []os.DirEntry) (retErr error) {
	sawDatabase := false
	for _, entry := range entries {
		name := entry.Name()
		entryPath := filepath.Join(dir, name)
		info, err := os.Lstat(entryPath)
		if err != nil {
			return opererr.Wrap(err,
				"cannot inspect store entry "+entryPath,
				automaticWhySafeState,
				automaticCmdFix,
			)
		}
		if name == storage.TreeName {
			if err := inspectAutomaticNode(entryPath, info, 0o700, true); err != nil {
				return err
			}
			if err := inspectDatabaseTree(entryPath); err != nil {
				return err
			}
			sawDatabase = true
			continue
		}
		if name == automaticCrashDir {
			if err := inspectCrashDir(entryPath, info); err != nil {
				return err
			}
			continue
		}
		if isAllowedAutomaticSidecar(name) {
			if err := inspectAutomaticNode(entryPath, info, 0o600, false); err != nil {
				return err
			}
			if err := probeRegularFileReadable(entryPath); err != nil {
				return err
			}
			continue
		}
		return refuseUnexpectedAutomaticEntry(entryPath, info)
	}
	if !sawDatabase {
		return opererr.New(
			"config directory "+dir+" contains files but no "+storage.TreeName+" store",
			automaticWhySafeState,
			automaticFixDoctor,
		)
	}

	store, err := storage.OpenReadOnly(dir, dir)
	if err != nil {
		return opererr.Wrap(err,
			"cannot open existing store in "+dir+" read-only",
			automaticWhyCreds,
			automaticFixDoctor,
		)
	}
	closed := false
	defer func() {
		if closed {
			return
		}
		if closeErr := store.Close(); closeErr != nil && retErr == nil {
			retErr = opererr.Wrap(closeErr,
				"cannot close existing store in "+dir,
				automaticWhySafeState,
				automaticFixDoctor,
			)
		}
	}()

	if err := validateStoreContents(store, dir); err != nil {
		return err
	}
	closed = true
	if closeErr := store.Close(); closeErr != nil {
		return opererr.Wrap(closeErr,
			"cannot close existing store in "+dir,
			automaticWhySafeState,
			automaticFixDoctor,
		)
	}
	return nil
}

func isAllowedAutomaticSidecar(name string) bool {
	switch name {
	case automaticLockFile, automaticRestartFile, automaticHostKeyFile:
		return true
	}
	return false
}

func inspectCrashDir(path string, info fs.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return opererr.New(
			"crash directory "+path+" is a symbolic link",
			automaticWhySafeState,
			automaticFixRmPrefix+path,
		)
	}
	if !info.IsDir() {
		return opererr.New(
			"crash path "+path+" is not a directory",
			automaticWhySafeState,
			automaticFixRmPrefix+path,
		)
	}
	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		return opererr.New(
			"crash directory "+path+" has permissive mode "+formatOctalPerm(info.Mode()),
			automaticWhySafeState,
			automaticFixChmodDir+path,
		)
	}
	if perm&0o400 == 0 {
		return opererr.New(
			"crash directory "+path+" is not readable ("+formatOctalPerm(info.Mode())+")",
			automaticWhySafeState,
			automaticFixChmodDir+path,
		)
	}
	return checkUnixOwner(path, info)
}

func refuseUnexpectedAutomaticEntry(entryPath string, info fs.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return opererr.New(
			"store entry "+entryPath+" is a symbolic link",
			automaticWhySafeState,
			automaticFixRmPrefix+entryPath,
		)
	}
	if info.IsDir() {
		return opererr.New(
			"unexpected directory "+entryPath+" in config folder",
			automaticWhySafeState,
			"rmdir "+entryPath,
		)
	}
	if !info.Mode().IsRegular() {
		return opererr.New(
			"store entry "+entryPath+" is not a regular file",
			automaticWhySafeState,
			automaticFixRmPrefix+entryPath,
		)
	}
	return opererr.New(
		"unexpected file "+entryPath+" in config folder",
		automaticWhySafeState,
		automaticFixRmPrefix+entryPath,
	)
}

func inspectDatabaseTree(dbPath string) error {
	stack := []string{dbPath}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		children, err := os.ReadDir(cur)
		if err != nil {
			return opererr.Wrap(err,
				"cannot list store subtree "+cur,
				automaticWhySafeState,
				automaticFixChmodDir+cur,
			)
		}
		for _, child := range children {
			childPath := filepath.Join(cur, child.Name())
			info, statErr := os.Lstat(childPath)
			if statErr != nil {
				return opererr.Wrap(statErr,
					"cannot inspect store node "+childPath,
					automaticWhySafeState,
					automaticCmdFix,
				)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return opererr.New(
					"store node "+childPath+" is a symbolic link",
					automaticWhySafeState,
					automaticFixRmPrefix+childPath,
				)
			}
			if info.IsDir() {
				if err := inspectAutomaticNode(childPath, info, 0o700, true); err != nil {
					return err
				}
				stack = append(stack, childPath)
				continue
			}
			if err := inspectAutomaticNode(childPath, info, 0o600, false); err != nil {
				return err
			}
			if err := probeRegularFileReadable(childPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func inspectAutomaticNode(path string, info fs.FileInfo, wantMode fs.FileMode, expectDir bool) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return opererr.New(
			"store node "+path+" is a symbolic link",
			automaticWhySafeState,
			automaticFixRmPrefix+path,
		)
	}
	if expectDir {
		if !info.IsDir() {
			return opererr.New(
				"store node "+path+" is not a directory",
				automaticWhySafeState,
				automaticFixRmPrefix+path,
			)
		}
	}
	if !expectDir {
		if !info.Mode().IsRegular() {
			return opererr.New(
				"store node "+path+" is not a regular file",
				automaticWhySafeState,
				automaticFixRmPrefix+path,
			)
		}
	}
	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		return opererr.New(
			"store node "+path+" has permissive mode "+formatOctalPerm(info.Mode()),
			automaticWhySafeState,
			automaticFixChmod+formatOctalPerm(wantMode)+" "+path,
		)
	}
	if perm&0o400 == 0 {
		return opererr.New(
			"store node "+path+" is not readable ("+formatOctalPerm(info.Mode())+")",
			automaticWhySafeState,
			automaticFixChmod+formatOctalPerm(wantMode)+" "+path,
		)
	}
	if expectDir {
		if perm != wantMode {
			return opererr.New(
				"store directory "+path+" has unexpected mode "+formatOctalPerm(info.Mode()),
				automaticWhySafeState,
				automaticFixChmod+formatOctalPerm(wantMode)+" "+path,
			)
		}
	}
	return checkUnixOwner(path, info)
}

func probeRegularFileReadable(path string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return opererr.Wrap(err,
			"store file "+path+" cannot be opened for reading",
			automaticWhySafeState,
			automaticFixChmod+"0600 "+path,
		)
	}
	var st unix.Stat_t
	statErr := unix.Fstat(fd, &st)
	closeErr := unix.Close(fd)
	if statErr != nil {
		return opererr.Wrap(errors.Join(statErr, closeErr),
			"store file "+path+" cannot be stated after open",
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	if closeErr != nil {
		return opererr.Wrap(closeErr,
			"store file "+path+" failed to close after inspection",
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG { //nolint:unconvert // Mode is uint16 on darwin and freebsd
		return opererr.New(
			"store file "+path+" changed to a non-regular file during inspection",
			automaticWhySafeState,
			automaticFixRmPrefix+path,
		)
	}
	return nil
}

func lookupZeServiceUID() (uint32, bool) {
	account, err := user.Lookup(automaticServiceUser)
	if err != nil {
		return 0, false
	}
	uid, parseErr := strconv.ParseUint(account.Uid, 10, 32)
	if parseErr != nil {
		return 0, false
	}
	return uint32(uid), true
}

func checkUnixOwner(path string, info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return opererr.New(
			"cannot determine owner of "+path,
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	callerUID := automaticGeteuid()
	if callerUID < 0 {
		return opererr.New(
			"cannot determine invoking user id to verify ownership of "+path,
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	if stat.Uid == uint32(callerUID) {
		return nil
	}
	if callerUID == 0 {
		if zeUID, zeFound := automaticLookupZeUID(); zeFound && zeUID > 0 && stat.Uid == zeUID {
			return nil
		}
	}
	var detail textbuf.Buffer
	detail.Str("expected uid ").Int(int64(callerUID))
	if callerUID == 0 {
		detail.Str(" or ").Str(automaticServiceUser)
	}
	detail.Str(", found uid ").Uint(uint64(stat.Uid))
	var fix textbuf.Buffer
	fix.Str("chown ").Int(int64(callerUID)).Byte(' ').Str(path)
	return opererr.New(
		path+" has unsafe ownership ("+detail.String()+")",
		automaticWhySafeState,
		fix.String(),
	)
}

func validateStoreContents(store storage.Storage, dir string) error {
	allKeys, err := store.ListKeys("")
	if err != nil {
		return opererr.Wrap(err,
			"cannot list keys in existing store "+dir,
			automaticWhySafeState,
			automaticFixDoctor,
		)
	}
	for _, key := range allKeys {
		if _, readErr := store.ReadKey(key); readErr != nil {
			return opererr.Wrap(readErr,
				"existing store key "+key+" in "+dir+" is corrupt or unreadable",
				automaticWhySafeState,
				"ze data check",
			)
		}
	}
	if err := validateStoreCredentials(store, dir); err != nil {
		return err
	}
	return validateStoreConfigs(store, dir)
}

func validateStoreCredentials(store storage.Storage, dir string) error {
	sshDefaultRaw, err := store.ReadKey(zefs.KeySSHDefault.Pattern)
	if err != nil {
		return opererr.Wrap(err,
			"existing store "+dir+" is missing "+zefs.KeySSHDefault.Pattern,
			automaticWhyCreds,
			automaticFixInitForce,
		)
	}
	sshDefault := strings.TrimSpace(string(sshDefaultRaw))
	host, port, ok := strings.Cut(sshDefault, "/")
	if !ok {
		return opererr.New(
			"existing store "+dir+" has malformed "+zefs.KeySSHDefault.Pattern,
			automaticWhyCreds,
			automaticFixInitForce,
		)
	}
	if host == "" {
		return opererr.New(
			"existing store "+dir+" has an empty host in "+zefs.KeySSHDefault.Pattern,
			automaticWhyCreds,
			automaticFixInitForce,
		)
	}
	if port == "" {
		return opererr.New(
			"existing store "+dir+" has an empty port in "+zefs.KeySSHDefault.Pattern,
			automaticWhyCreds,
			automaticFixInitForce,
		)
	}
	if strings.Contains(port, "/") {
		return opererr.New(
			"existing store "+dir+" has an invalid endpoint in "+zefs.KeySSHDefault.Pattern,
			automaticWhyCreds,
			automaticFixInitForce,
		)
	}

	requiredTextKeys := []string{
		zefs.KeySSHUsername.Key(host, port),
		zefs.KeyLocalAdminUsername.Pattern,
	}
	for _, key := range requiredTextKeys {
		val, readErr := store.ReadKey(key)
		if readErr != nil {
			return opererr.Wrap(readErr,
				"existing store "+dir+" is missing "+key,
				automaticWhyCreds,
				automaticFixInitForce,
			)
		}
		if len(bytes.TrimSpace(val)) == 0 {
			return opererr.New(
				"existing store "+dir+" has empty credential key "+key,
				automaticWhyCreds,
				automaticFixInitForce,
			)
		}
	}

	requiredHashKeys := []string{
		zefs.KeySSHPassword.Key(host, port),
		zefs.KeyLocalAdminPassword.Pattern,
	}
	for _, key := range requiredHashKeys {
		val, readErr := store.ReadKey(key)
		if readErr != nil {
			return opererr.Wrap(readErr,
				"existing store "+dir+" is missing "+key,
				automaticWhyCreds,
				automaticFixInitForce,
			)
		}
		if _, costErr := bcrypt.Cost(bytes.TrimSpace(val)); costErr != nil {
			return opererr.Wrap(costErr,
				"existing store "+dir+" has invalid bcrypt hash in "+key,
				automaticWhyCreds,
				automaticFixInitForce,
			)
		}
	}
	return nil
}

func validateStoreConfigs(store storage.Storage, dir string) error {
	activeKeys, err := store.ListKeys(zefs.KeyFileActive.Prefix())
	if err != nil {
		return opererr.Wrap(err,
			"cannot list active config keys in "+dir,
			automaticWhyConfig,
			automaticFixDoctor,
		)
	}
	confCount := 0
	for _, key := range activeKeys {
		if !strings.HasSuffix(key, ".conf") {
			continue
		}
		confCount++
		rawCfg, readErr := store.ReadKey(key)
		if readErr != nil {
			return opererr.Wrap(readErr,
				"cannot read active config "+key+" in "+dir,
				automaticWhyConfig,
				automaticFixDoctor,
			)
		}
		if len(bytes.TrimSpace(rawCfg)) == 0 {
			return opererr.New(
				"active config "+key+" in "+dir+" is empty",
				automaticWhyConfig,
				automaticFixValidate,
			)
		}
		activePath := filepath.Join(dir, filepath.Base(key))
		if _, parseErr := automaticReadConfig(string(rawCfg), activePath, nil); parseErr != nil {
			return opererr.Wrap(parseErr,
				"active config "+key+" in "+dir+" is invalid",
				automaticWhyConfig,
				automaticFixValidate,
			)
		}
	}
	if confCount == 0 {
		return opererr.New(
			"existing store "+dir+" holds no active .conf under "+zefs.KeyFileActive.Prefix(),
			automaticWhyConfig,
			automaticFixInitForce,
		)
	}
	defaultName, nameErr := resolve.DefaultConfig(store)
	if nameErr != nil {
		return opererr.Wrap(nameErr,
			"cannot resolve default active config name in "+dir,
			automaticWhyConfig,
			automaticFixDoctor,
		)
	}
	defaultCfg, readErr := storage.ReadActiveConfig(store, defaultName)
	if readErr != nil {
		return opererr.Wrap(readErr,
			"cannot read active config "+defaultName+" in "+dir,
			automaticWhyConfig,
			automaticFixDoctor,
		)
	}
	if _, parseErr := automaticReadConfig(string(defaultCfg), filepath.Join(dir, defaultName), nil); parseErr != nil {
		return opererr.Wrap(parseErr,
			"active config "+defaultName+" in "+dir+" is invalid",
			automaticWhyConfig,
			automaticFixValidate,
		)
	}
	return nil
}

func bootstrapAutomaticDir(state automaticTarget) error {
	hashedPassword, err := generateAutomaticPasswordHash()
	if err != nil {
		return err
	}
	defer zeroBytes(hashedPassword)

	hostname := automaticInstanceName()
	configName := storage.InstanceConfigName([]byte(hostname))
	cfgBytes, err := buildAutomaticConfig(state.path, configName)
	if err != nil {
		return err
	}

	store, err := populateAutomaticStore(state.path, hostname, configName, cfgBytes, hashedPassword)
	if err != nil {
		cleanupAutomaticPartial(state)
		return err
	}
	if closeErr := store.Close(); closeErr != nil {
		cleanupAutomaticPartial(state)
		return opererr.Wrap(closeErr,
			"failed to close newly initialized store in "+state.path,
			"incomplete automatic initialization must not leave partial database state behind",
			automaticCmdFix,
		)
	}
	if err := enforceAutomaticPermissions(state.path); err != nil {
		cleanupAutomaticPartial(state)
		return err
	}
	return nil
}

func generateAutomaticPasswordHash() ([]byte, error) {
	rawSecret := make([]byte, automaticEntropyBytes)
	defer zeroBytes(rawSecret)
	if _, err := io.ReadFull(automaticRandReader, rawSecret); err != nil {
		return nil, opererr.Wrap(err,
			"failed to read random credential entropy for "+flagAutomatic,
			flagAutomatic+" requires 32 cryptographic random bytes to seed local admin credentials",
			automaticCmdFix,
		)
	}
	encodedSecret := make([]byte, base64.RawURLEncoding.EncodedLen(len(rawSecret)))
	defer zeroBytes(encodedSecret)
	base64.RawURLEncoding.Encode(encodedSecret, rawSecret)
	zeroBytes(rawSecret)

	hashedPassword, err := bcrypt.GenerateFromPassword(encodedSecret, bcrypt.DefaultCost)
	zeroBytes(encodedSecret)
	if err != nil {
		return nil, opererr.Wrap(err,
			"failed to hash generated credential for "+flagAutomatic,
			"credentials must be stored as bcrypt hashes without writing plaintext secrets",
			automaticCmdFix,
		)
	}
	return hashedPassword, nil
}

func buildAutomaticConfig(dir, configName string) ([]byte, error) {
	var cfgBuf textbuf.Buffer
	writeSSHListener(&cfgBuf, defaultHost, defaultPort)
	cfgText := cfgBuf.String()
	cfgPath := filepath.Join(dir, configName)
	if _, err := automaticReadConfig(cfgText, cfgPath, nil); err != nil {
		return nil, opererr.Wrap(err,
			"generated automatic initial configuration failed validation",
			"an automatic bootstrap must never commit an unreadable or invalid initial config",
			automaticCmdFix,
		)
	}
	return []byte(cfgText), nil
}

func populateAutomaticStore(dir, hostname, configName string, cfgBytes, hashedPassword []byte) (storage.Storage, error) {
	populate := func(store storage.Storage) error {
		type keyValue struct {
			key   string
			value []byte
		}
		entries := []keyValue{
			{zefs.KeySSHUsername.Key(defaultHost, defaultPort), []byte(automaticUser)},
			{zefs.KeySSHPassword.Key(defaultHost, defaultPort), hashedPassword},
			{zefs.KeyLocalAdminUsername.Pattern, []byte(automaticUser)},
			{zefs.KeyLocalAdminPassword.Pattern, hashedPassword},
			{zefs.KeySSHDefault.Pattern, []byte(defaultHost + "/" + defaultPort)},
			{keyManaged, []byte(automaticManagedFalse)},
		}
		if hostname != "" {
			entries = append(entries, keyValue{keyIdentityName, []byte(hostname)})
		}
		entries = append(entries, keyValue{zefs.KeyFileActive.Key(configName), cfgBytes})

		for _, item := range entries {
			if err := store.WriteKey(item.key, item.value); err != nil {
				return opererr.Wrap(err,
					"failed to write "+item.key+" while initializing "+dir,
					"automatic bootstrap writes every required credential and config key atomically",
					automaticCmdFix,
				)
			}
		}
		return nil
	}

	store, err := automaticCreatePopulated(dir, populate)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return nil, opErr
		}
		return nil, opererr.Wrap(err,
			"failed to initialize automatic store in "+dir,
			"atomic store creation could not populate "+filepath.Join(dir, storage.TreeName),
			automaticCmdFix,
		)
	}
	return store, nil
}

func enforceAutomaticPermissions(dir string) error {
	if err := automaticChmod(dir, 0o700); err != nil {
		return opererr.Wrap(err,
			"failed to set 0700 permissions on "+dir,
			"config directory permissions must remain restricted to owner access",
			automaticCmdFix,
		)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return opererr.Wrap(err,
			"failed to verify created entries in "+dir,
			automaticWhySafeState,
			automaticCmdFix,
		)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == automaticCrashDir {
			continue
		}
		entryPath := filepath.Join(dir, name)
		if entry.IsDir() {
			if err := automaticChmod(entryPath, 0o700); err != nil {
				return opererr.Wrap(err,
					"failed to set 0700 permissions on "+entryPath,
					"store directory permissions must remain restricted to owner access",
					automaticCmdFix,
				)
			}
			continue
		}
		if err := automaticChmod(entryPath, 0o600); err != nil {
			return opererr.Wrap(err,
				"failed to set 0600 permissions on "+entryPath,
				"store file permissions must remain restricted to owner access",
				automaticCmdFix,
			)
		}
	}
	return nil
}

func cleanupAutomaticPartial(state automaticTarget) {
	if !state.dirExists {
		if state.createdDirRoot != "" {
			_ = os.RemoveAll(state.createdDirRoot) //nolint:errcheck // best-effort rollback of newly created directories
		}
		return
	}
	entries, err := os.ReadDir(state.path)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if shouldRemovePartialEntry(name) {
			_ = os.RemoveAll(filepath.Join(state.path, name)) //nolint:errcheck // best-effort rollback inside newly populated empty directory
		}
	}
}

func shouldRemovePartialEntry(name string) bool {
	switch name {
	case storage.TreeName, automaticLockFile, automaticRestartFile:
		return true
	}
	return strings.HasPrefix(name, automaticStagePrefix)
}

func automaticInstanceName() string {
	hostname, err := os.Hostname()
	// refuse-by-default: guards bootstrapAutomaticDir -- an unreadable host name falls back to the default ze.conf instance config name instead of failing bootstrap
	if err != nil {
		return ""
	}
	return strings.TrimSpace(hostname)
}

func formatOctalPerm(mode fs.FileMode) string {
	perm := mode.Perm()
	var buf textbuf.Buffer
	buf.Byte('0')
	buf.Byte(byte('0' + (perm>>6)&0o7))
	buf.Byte(byte('0' + (perm>>3)&0o7))
	buf.Byte(byte('0' + perm&0o7))
	return buf.String()
}

func zeroBytes(buf []byte) {
	clear(buf)
}
