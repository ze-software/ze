// Design: docs/architecture/testing/runner-architecture.md -- shared fixture schema publication.

package externalyang

import "github.com/ze-software/ze/pkg/plugin/rpc"

const participantText = `module acme-participant-conf {
    namespace "urn:acme:participant:conf";
    prefix acme;

    container acme-participant {
        description "Settings of the external participant fixture.";

        container worker {
            presence "Configure the test worker.";
            description "A worker that can receive and send bus messages.";
        }
    }
}
`

// ParticipantConfig supplies the same module and bus declaration to the
// external fixture's Stage 1 response and to the repository config corpus.
func ParticipantConfig() ConfigDeclaration {
	const module = "acme-participant-conf"
	return ConfigDeclaration{
		Plugin: "acme-participant",
		Module: Module{Name: module, Namespace: "urn:acme:participant:conf", Text: participantText},
		ParticipantNodes: []rpc.ParticipantNodeDecl{{
			Module: module, Prefix: "acme", SchemaPath: "/acme:acme-participant/acme:worker",
		}},
	}
}
