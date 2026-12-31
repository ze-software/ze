// Design: docs/architecture/pki/pki-store.md -- daemon authority selection and downgrade recovery.
// Related: declared_plugins.go -- Stage 1 needs its issuing authority before fork.

package hub

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/version"
)

// recoveredBootConfig carries the admitted inspection until activation. A
// process that forked early retains its original root even if source differs.
type recoveredBootConfig struct {
	config     *zeconfig.LoadConfigResult
	data       []byte
	source     zepki.LocalCASource
	inspection zepki.LocalCAInspection
}

func localCAForEarlyPlugins(source zepki.LocalCASource, store storage.Storage, data []byte) (*zepki.Root, error) {
	inspection, err := source.Inspect(store)
	if err != nil {
		return nil, localCASourceFailure(source, err)
	}
	if inspection.Root() == nil && newerConfig(data) {
		return nil, localCARecoveryRefusal(nil, "the newer configuration requires an early plugin fork, but "+
			source.Description()+" has no verified CA pair to give that plugin")
	}
	return activateBootLocalCA(source, inspection)
}

// recoverBootConfig attempts recovery after a newer-stamped config fails to
// load. The caller MUST pass its persistent store and newer-stamped input.
func recoverBootConfig(store storage.Storage, path string, current []byte, plugins []string, earlyRoot *zepki.Root) (*recoveredBootConfig, error) {
	originalRoot := earlyRoot
	var original zepki.LocalCAInspection
	if originalRoot == nil {
		source, err := scopedLocalCA(string(current))
		if err != nil {
			return nil, localCARecoveryRefusal(err, "the current configuration's pki local-ca selection could not be read")
		}
		original, err = source.Inspect(store)
		if err != nil {
			return nil, localCARecoveryRefusal(err, "the current CA at "+source.Description()+" could not be verified")
		}
		originalRoot = original.Root()
		if originalRoot == nil {
			if err := zepki.CheckLegacyLocalCA(); err != nil {
				return nil, localCARecoveryRefusal(err, "generation at the current CA destination is blocked")
			}
		}
	}

	recovered := &recoveredBootConfig{}
	var caRefusal error
	loaded, err := zeconfig.RecoverConfig(store, path, current, plugins, func(tree *zeconfig.Tree) bool {
		source, inspection, admitErr := inspectRecoveryLocalCA(store, tree, originalRoot, original)
		if admitErr != nil {
			caRefusal = admitErr
			return false
		}
		recovered.source, recovered.inspection = source, inspection
		return true
	}, func(content []byte) error {
		if err := publishRecoveredConfig(store, path, current, content); err != nil {
			return err
		}
		recovered.data = content
		return nil
	})
	if err != nil {
		return nil, localCARecoveryRefusal(err, "the rollback history could not be read or promoted safely")
	}
	if loaded == nil {
		if caRefusal != nil {
			return nil, caRefusal
		}
		return nil, localCARecoveryRefusal(nil, "rollback history contains no configuration this Ze build can validate")
	}
	recovered.config = loaded
	recordDowngradeRecovery(path)
	return recovered, nil
}

func inspectRecoveryLocalCA(store storage.Storage, tree *zeconfig.Tree, originalRoot *zepki.Root, original zepki.LocalCAInspection) (zepki.LocalCASource, zepki.LocalCAInspection, error) {
	source, err := zepki.ParseLocalCASource(tree)
	if err != nil {
		return source, zepki.LocalCAInspection{}, localCARecoveryRefusal(err, "a historical configuration's pki local-ca selection was invalid")
	}
	inspection, err := source.Inspect(store)
	if err != nil {
		return source, inspection, localCARecoveryRefusal(err, "the historical CA at "+source.Description()+" could not be verified")
	}
	if originalRoot == nil {
		if original.SameGenerationDestination(inspection) {
			return source, inspection, nil
		}
	} else if candidate := inspection.Root(); candidate != nil && bytes.Equal(originalRoot.Certificate().Raw, candidate.Certificate().Raw) {
		return source, inspection, nil
	}
	return source, inspection, localCARecoveryRefusal(nil, "the historical CA at "+source.Description()+" does not preserve the current trust anchor")
}

func scopedLocalCA(text string) (zepki.LocalCASource, error) {
	tree, err := zeconfig.ReadFirstPassSubtree(text, "pki", "local-ca")
	if err != nil {
		return zepki.LocalCASource{}, err
	}
	return zepki.ParseLocalCASource(tree)
}

func newerConfig(data []byte) bool {
	return version.IsNewerRelease(zeconfig.ScanStampRelease(data), version.Release())
}

func activateBootLocalCA(source zepki.LocalCASource, inspection zepki.LocalCAInspection) (*zepki.Root, error) {
	root, err := inspection.Activate()
	if err != nil {
		return nil, localCASourceFailure(source, err)
	}
	return root, nil
}

func localCASourceFailure(source zepki.LocalCASource, cause error) error {
	if _, typed := errors.AsType[*opererr.Error](cause); typed {
		return cause // The source reader owns the usable recovery instruction.
	}
	return opererr.Wrap(cause, "the local CA is unavailable at "+source.Description(),
		"Ze cannot issue a certificate for a listener that depends on this CA",
		"repair access to the selected CA pair or restore both matching halves from a verified backup")
}

func localCARecoveryRefusal(cause error, why string) error {
	return opererr.Wrap(errors.Join(zepki.ErrLocalCARecovery, cause),
		"automatic configuration recovery could not preserve the local CA", why,
		"run the newer Ze binary or start Ze explicitly with a verified compatible configuration file")
}

func refuseBootLocalCA(err error) int {
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		refusal = opererr.Wrap(err, "the local CA could not prepare the startup TLS certificate",
			"the listener must serve a certificate that its clients can verify",
			"configure pki local-ca with a CA that can issue a certificate for this listener, then restart Ze")
	}
	fmt.Fprintln(os.Stderr, "error:", refusal.Error())
	zepki.RecordLocalCAStartupFailure(refusal)
	return 1
}

func localCAIssuerRefused(err error) bool {
	return errors.Is(err, zepki.ErrLocalCAIssuer) || errors.Is(err, zepki.ErrIssueLeafNamesTheRoot)
}

func localCAAuthority(root *zepki.Root) zePlugin.Authority {
	if root == nil {
		return nil // The consumers receive absence rather than a typed nil.
	}
	return root
}

func refuseLocalCAReload(boot zepki.LocalCASource, text string, firstPass *zeconfig.FirstPassResult) error {
	var candidate zepki.LocalCASource
	var err error
	if firstPass == nil {
		candidate, err = scopedLocalCA(text)
	} else {
		candidate, err = zepki.ParseLocalCASource(firstPass.EarlyConfig())
	}
	if err != nil {
		return opererr.Wrap(err, "the reload could not read pki local-ca",
			"Ze must verify that the candidate keeps the daemon's CA selection before applying other changes",
			"correct pki local-ca, then validate the configuration and retry")
	}
	if !boot.Equal(candidate) {
		return opererr.New("the reload would change pki local-ca to "+candidate.Description(),
			"the running daemon uses "+boot.Description()+" for its lifetime",
			privilege.RestartRemedy())
	}
	return nil
}
