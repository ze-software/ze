// Design: docs/architecture/appliance/builder.md -- appliance directory resolution

package appliance

import (
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/env"
)

// envTypeString is the env registry's name for a free-text value.
const envTypeString = "string"

const (
	applianceDirKey         = "ze.appliance.dir"
	defaultSubdir           = "ze/appliances"
	configFileName          = "appliance.json"
	secretsDirName          = "secrets"
	tlsDirName              = "tls"
	databaseFileName        = "database.zefs"
	sharedDirName           = "_shared"
	imageSigningKeyFile     = "image-signing.key"
	imageSigningPubFile     = "image-signing.pub"
	lastIssuedFile          = "last-issued.txt"
	imageSigningPubRootPath = "/etc/ze/image-signing.pub"
	zePackagePath           = "github.com/ze-software/ze/cmd/ze"
)

var _ = env.MustRegister(env.EnvEntry{Key: applianceDirKey, Type: envTypeString, Description: "Override appliance directory"})

func ResolveDir(flagDir string) string {
	if flagDir != "" {
		return flagDir
	}
	if envDir := env.Get(applianceDirKey); envDir != "" {
		return envDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", defaultSubdir)
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	return filepath.Join(configHome, defaultSubdir)
}

func AppliancePath(baseDir, name string) string {
	return filepath.Join(baseDir, name)
}

func ConfigPath(baseDir, name string) string {
	return filepath.Join(baseDir, name, configFileName)
}

func SecretsDir(baseDir, name string) string {
	return filepath.Join(baseDir, name, secretsDirName)
}

func tLSDir(baseDir, name string) string {
	return filepath.Join(baseDir, name, secretsDirName, tlsDirName)
}

func databasePath(baseDir, name string) string {
	return filepath.Join(baseDir, name, databaseFileName)
}
