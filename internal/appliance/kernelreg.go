// Design: docs/architecture/appliance/kernel-profiles.md - installer kernel profile registry

package appliance

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
)

const (
	defaultKernelProfile = "qemu"
	hardwareKMSProfile   = "hardware-kms"
	kernelConfigName     = "kernel.config"
	kernelRequireName    = "kernel.require"
	// kernelCommonDir holds shared config fragments pulled in by a
	// `# ze-include: <name>` directive. The native builder receives this
	// resolver's explicit fragment order, and reads the same declaration.
	kernelCommonDir = kernelbuilder.DefaultCommonDir
)

var validKernelProfileRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type kernelProfileResolution struct {
	Name      string
	SourceDir string
	Fragments []string
	Manifests []string
}

func validateKernelProfileName(profile string) error {
	if !validKernelProfileRe.MatchString(profile) {
		return fmt.Errorf("kernel profile %q: must match %s; use lowercase letters, digits, and dashes", profile, validKernelProfileRe.String())
	}
	return nil
}

// RuntimeKernelLayers answers the config fragments and require manifests
// Ze's shipped runtime kernel is built from, in the order the builder layers
// them, read under tree: kernel.config, a `# ze-base:` profile when one is
// declared, runtime.config, then every `# ze-include:` fragment. It is the
// builder's own resolution (resolveKernelProfile), so a reader that judges
// what the shipped kernel carries cannot drift from what the build reads.
func RuntimeKernelLayers(tree string) (fragments, manifests []string, err error) {
	resolved, err := resolveKernelProfileFrom(filepath.Join(tree, runtimeKernelConfigDir),
		filepath.Join(tree, kernelCommonDir), runtimeKernelProfile)
	if err != nil {
		return nil, nil, err
	}
	return resolved.Fragments, resolved.Manifests, nil
}

const (
	// kernelSymbolPrefix opens the name of every kernel option in a fragment.
	kernelSymbolPrefix = "CONFIG_"

	// kernelUnsetSuffix closes kconfig's `# CONFIG_<name> is not set` line,
	// which unsets an option a line before it set.
	kernelUnsetSuffix = " is not set"
)

// kernelSymbolRe tells an unset line's option name from a sentence that ends
// in the same words.
var kernelSymbolRe = regexp.MustCompile(`^` + kernelSymbolPrefix + `[A-Z0-9_]+$`)

// kernelOptionState is what the last line that names an option asks for.
type kernelOptionState uint8

const (
	// kernelOptionUnspecified is the state of an option no fragment names. The
	// reader never stores it.
	kernelOptionUnspecified kernelOptionState = iota //nolint:unused // Zero value reserved as Unspecified; the reader never names it.
	// kernelOptionBuiltIn is an option set to y.
	kernelOptionBuiltIn
	// kernelOptionLoadable is an option set to m.
	kernelOptionLoadable
	// kernelOptionUnset is an option a `# CONFIG_<name> is not set` line names.
	kernelOptionUnset
	// kernelOptionOther is an option set to any other value: n, a string or a
	// number.
	kernelOptionOther
)

// KernelOption is what the runtime kernel's fragments ask of one kernel
// option. The zero value is an option no fragment names.
type KernelOption struct {
	state kernelOptionState
	// value is the text after the `=`, as written. It is empty for an unset
	// option.
	value string
	// fragment is the path of the file whose line gave the state.
	fragment string
}

// BuiltIn answers whether the fragments ask for the option at =y.
func (o KernelOption) BuiltIn() bool {
	return o.state == kernelOptionBuiltIn
}

// RuntimeKernelOptions answers what fragments ask of each kernel option they
// name, keyed CONFIG_<name>. It is the one reader of the runtime fragments'
// values, and fragments is the list RuntimeKernelLayers answers. The files are
// read in the order given and the last line that names an option wins, as in
// the build, so an include overrides every profile fragment. An option no
// fragment names is absent from the answer.
//
// It reads what the build is asked for. A built kernel can still differ,
// because defconfig supplies options no fragment names and kconfig drops one
// whose dependencies are unmet.
//
// A fragment that cannot be read is an error, which wraps the *fs.PathError of
// the read, and then no option is answered.
func RuntimeKernelOptions(fragments []string) (map[string]KernelOption, error) {
	options := map[string]KernelOption{}
	for _, fragment := range fragments {
		raw, err := os.ReadFile(fragment) //nolint:gosec // the caller passes the builder's own fragment list, not input
		if err != nil {
			return nil, fmt.Errorf("read runtime kernel fragment: %w", err)
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			symbol, option, named := parseKernelOptionLine(line)
			if !named {
				continue
			}
			option.fragment = fragment
			options[symbol] = option
		}
	}
	return options, nil
}

// parseKernelOptionLine answers the option one fragment line names and what the
// line asks of it. named is false for a line that sets and unsets nothing.
func parseKernelOptionLine(line string) (symbol string, option KernelOption, named bool) {
	line = strings.TrimSpace(line)
	if unset, disabled := strings.CutSuffix(line, kernelUnsetSuffix); disabled {
		name, commented := strings.CutPrefix(unset, "# ")
		if !commented {
			return "", KernelOption{}, false
		}
		if !kernelSymbolRe.MatchString(name) {
			return "", KernelOption{}, false
		}
		return name, KernelOption{state: kernelOptionUnset}, true
	}

	symbol, value, assigned := strings.Cut(line, "=")
	if !assigned {
		return "", KernelOption{}, false
	}
	if !strings.HasPrefix(symbol, kernelSymbolPrefix) {
		return "", KernelOption{}, false
	}
	switch value {
	case "y":
		return symbol, KernelOption{state: kernelOptionBuiltIn, value: value}, true
	case "m":
		return symbol, KernelOption{state: kernelOptionLoadable, value: value}, true
	default:
		return symbol, KernelOption{state: kernelOptionOther, value: value}, true
	}
}

func kernelSourcePath(root, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(root, name)
}

func kernelRelativePath(root, name string) (string, error) {
	absolute := kernelSourcePath(root, name)
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return "", err
	}
	if relative == ".." {
		return "", fmt.Errorf("kernel input %s escapes selected source root %s", name, root)
	}
	if strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("kernel input %s escapes selected source root %s", name, root)
	}
	return relative, nil
}

func kernelRelativePaths(root string, names []string) ([]string, error) {
	labels := make([]string, len(names))
	for index, name := range names {
		label, err := kernelRelativePath(root, name)
		if err != nil {
			return nil, err
		}
		labels[index] = label
	}
	return labels, nil
}

func resolveKernelProfile(root, srcDir, profile string) (kernelProfileResolution, error) {
	return resolveKernelProfileFrom(kernelSourcePath(root, srcDir),
		filepath.Join(root, kernelCommonDir), profile)
}

// resolveKernelProfileFrom is resolveKernelProfile with the shared include
// directory named, so a caller judging another checkout reads its includes.
func resolveKernelProfileFrom(srcDir, commonDir, profile string) (kernelProfileResolution, error) {
	if err := validateKernelProfileName(profile); err != nil {
		return kernelProfileResolution{}, err
	}

	kernelConfig := filepath.Join(srcDir, kernelConfigName)
	kernelRequire := filepath.Join(srcDir, kernelRequireName)
	if err := requireFile(kernelConfig, "base config fragment"); err != nil {
		return kernelProfileResolution{}, err
	}
	if err := requireFile(kernelRequire, "base require manifest"); err != nil {
		return kernelProfileResolution{}, err
	}

	profileConfig := filepath.Join(srcDir, profile+".config")
	profileRequire := filepath.Join(srcDir, profile+".require")
	if err := requireFile(profileConfig, "profile config fragment"); err != nil {
		return kernelProfileResolution{}, fmt.Errorf("kernel profile %q: missing config fragment %s; add %s.config and %s.require: %w", profile, profileConfig, profile, profile, err)
	}
	if err := requireFile(profileRequire, "profile require manifest"); err != nil {
		return kernelProfileResolution{}, fmt.Errorf("kernel profile %q: no require manifest at %s; add %s.require before building this profile: %w", profile, profileRequire, profile, err)
	}

	fragments := []string{kernelConfig}
	manifests := []string{kernelRequire}
	base, err := readKernelProfileBase(profileConfig)
	if err != nil {
		return kernelProfileResolution{}, fmt.Errorf("kernel profile %q: %w", profile, err)
	}
	if base != "" {
		if err := validateKernelProfileName(base); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q base %q: %w", profile, base, err)
		}
		baseConfig := filepath.Join(srcDir, base+".config")
		baseRequire := filepath.Join(srcDir, base+".require")
		if err := requireFile(baseConfig, "base profile config fragment"); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q base %q: missing config fragment %s: %w", profile, base, baseConfig, err)
		}
		if err := requireFile(baseRequire, "base profile require manifest"); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q base %q: no require manifest at %s: %w", profile, base, baseRequire, err)
		}
		nestedBase, err := readKernelProfileBase(baseConfig)
		if err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q base %q: %w", profile, base, err)
		}
		if nestedBase != "" {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q base %q declares ze-base %q; only one level of ze-base is supported", profile, base, nestedBase)
		}
		fragments = append(fragments, baseConfig)
		manifests = append(manifests, baseRequire)
	}
	fragments = append(fragments, profileConfig)
	manifests = append(manifests, profileRequire)

	includes, err := collectKernelIncludes(fragments)
	if err != nil {
		return kernelProfileResolution{}, fmt.Errorf("kernel profile %q: %w", profile, err)
	}
	for _, inc := range includes {
		if err := validateKernelProfileName(inc); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q include %q: %w", profile, inc, err)
		}
		incConfig := filepath.Join(commonDir, inc+".config")
		incRequire := filepath.Join(commonDir, inc+".require")
		if err := requireFile(incConfig, "shared include config fragment"); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q include %q: missing shared fragment %s: %w", profile, inc, incConfig, err)
		}
		if err := requireFile(incRequire, "shared include require manifest"); err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q include %q: missing shared require manifest %s: %w", profile, inc, incRequire, err)
		}
		nested, err := readKernelProfileIncludes(incConfig)
		if err != nil {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q include %q: %w", profile, inc, err)
		}
		if len(nested) > 0 {
			return kernelProfileResolution{}, fmt.Errorf("kernel profile %q include %q declares ze-include %v; nested includes are not supported (one level only)", profile, inc, nested)
		}
		fragments = append(fragments, incConfig)
		manifests = append(manifests, incRequire)
	}

	return kernelProfileResolution{
		Name:      profile,
		SourceDir: srcDir,
		Fragments: fragments,
		Manifests: manifests,
	}, nil
}

// collectKernelIncludes scans fragments in resolution order for
// `# ze-include: <name>` directives, returning each shared fragment once in
// first-seen order.
func collectKernelIncludes(fragments []string) ([]string, error) {
	var includes []string
	seen := make(map[string]bool)
	for _, fragment := range fragments {
		names, err := readKernelProfileIncludes(fragment)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if !seen[name] {
				seen[name] = true
				includes = append(includes, name)
			}
		}
	}
	return includes, nil
}

func readKernelProfileIncludes(path string) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // fragment paths are built from validated tokens
	if err != nil {
		return nil, fmt.Errorf("read config fragment %s: %w", path, err)
	}
	var includes []string
	for lineNo, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "# ze-include:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "# ze-include:"))
		if value == "" {
			return nil, fmt.Errorf("%s:%d empty ze-include value", path, lineNo+1)
		}
		includes = append(includes, value)
	}
	return includes, nil
}

func registeredKernelProfiles(srcDir string) ([]string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("scan kernel profile registry %s: %w", srcDir, err)
	}
	profiles := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".config") || name == kernelConfigName {
			continue
		}
		profile := strings.TrimSuffix(name, ".config")
		if !validKernelProfileRe.MatchString(profile) {
			continue
		}
		if _, err := os.Stat(filepath.Join(srcDir, profile+".require")); err != nil {
			continue
		}
		profiles = append(profiles, profile)
	}
	slices.Sort(profiles)
	return profiles, nil
}

func requireFile(path, label string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s %s not found", label, path)
	}
	if info.IsDir() {
		return fmt.Errorf("%s %s is a directory", label, path)
	}
	return nil
}

func readKernelProfileBase(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // profile paths are built from validated tokens
	if err != nil {
		return "", fmt.Errorf("read config fragment %s: %w", path, err)
	}
	var base string
	for lineNo, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "# ze-base:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "# ze-base:"))
		if value == "" {
			return "", fmt.Errorf("%s:%d empty ze-base value", path, lineNo+1)
		}
		if base != "" {
			return "", fmt.Errorf("%s:%d duplicate ze-base value", path, lineNo+1)
		}
		base = value
	}
	return base, nil
}
