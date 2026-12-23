// Design: docs/architecture/testing/interop.md -- the IRR and PeeringDB servers Ze asks.
// Related: prepare.go -- scenarioPeers starts these before Ze.
package bgp

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// peerIRR and peerPeeringDB are Ze's own mock servers (`le mock irr`,
	// `le mock peeringdb`). Each name is also the mock's command word.
	peerIRR       = "irr"
	peerPeeringDB = "peeringdb"

	irrServerFile       = "irr-server"
	peeringDBServerFile = "peeringdb-server"

	irrServerHost       = uint8(16)
	peeringDBServerHost = uint8(17)

	registryPortFlag = "--port"

	// mockBindEveryAddress makes a mock server in its own container listen on
	// every address, so Ze reaches it at the address the lab gave the container.
	mockBindEveryAddress = "0.0.0.0"
)

// addRegistryServers adds one mock server for each of irr-server and
// peeringdb-server the scenario carries. The file holds the mock's arguments,
// --port among them. Each server listens before Ze starts, so Ze's first
// question is answered and is not asked again a minute later.
func addRegistryServers(peers []interoplab.PeerConfig, scenario, suffix string) ([]interoplab.PeerConfig, error) {
	for _, server := range []struct {
		file, peer string
		host       uint8
	}{
		{irrServerFile, peerIRR, irrServerHost},
		{peeringDBServerFile, peerPeeringDB, peeringDBServerHost},
	} {
		if !regularFile(filepath.Join(scenario, server.file)) {
			continue
		}
		arguments, err := readArguments(scenario, server.file)
		if err != nil {
			return nil, err
		}
		flag := slices.Index(arguments, registryPortFlag)
		if flag < 0 {
			return nil, fmt.Errorf("%s names no %s", server.file, registryPortFlag)
		}
		if flag+1 == len(arguments) {
			return nil, fmt.Errorf("%s gives %s no value", server.file, registryPortFlag)
		}
		peers = append(peers, interoplab.PeerConfig{
			Name: server.peer, Container: containerName(server.peer, suffix), Image: "ze", Host: server.host,
			Arguments: []string{dockerEntrypointFlag, leBinary},
			Command:   append([]string{leMockWord, server.peer, "--bind", mockBindEveryAddress}, arguments...),
			Ready:     listenerReadyProbe([]string{arguments[flag+1]}),
		})
	}
	return peers, nil
}
