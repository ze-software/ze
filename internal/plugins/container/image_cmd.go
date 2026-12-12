// Design: docs/architecture/container/image-store.md -- the image commands: their paths, proxies and handlers
// Related: storeseam_operations.go -- the operations each handler calls
// Related: container.go -- handleCommand, which looks the handlers up
// Related: register.go -- where the proxies are registered

package container

import (
	"context"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The image commands: the plugin command each declares, and the wire method
// its YANG node binds (yang/ze-container-cmd.yang). As for the restart, a
// plugin command is the path of its YANG command node, the keyword of its
// first leaf included (`delete container volume name`), because the daemon
// judges the forwarded words again against the leaves the model declares for
// the plugin command before it asks the process (routeToProcess): a shorter
// plugin command names a node that declares no leaf, and every forwarded word
// would be refused there. The two strings of each pair are the contract
// between the schema, the proxy registration and handleCommand.
const (
	cmdShowImageList        = "show container image list"
	cmdShowStore            = "show container store"
	cmdShowVolumeList       = "show container volume list"
	cmdCreateImage          = "create container image reference"
	cmdUpdateImage          = "update container image name"
	cmdUpdateImageRollback  = "update container image rollback name"
	cmdDeleteImage          = "delete container image digest"
	cmdDeleteImageAll       = "delete container image all"
	cmdDeleteVolume         = "delete container volume name"
	cmdClearLayer           = "clear container layer name"
	wireShowImageList       = "ze-container:show-image-list"
	wireShowStore           = "ze-container:show-store"
	wireShowVolumeList      = "ze-container:show-volume-list"
	wireCreateImage         = "ze-container:create-image"
	wireUpdateImage         = "ze-container:update-image"
	wireUpdateImageRollback = "ze-container:update-image-rollback"
	wireDeleteImage         = "ze-container:delete-image"
	wireDeleteImageAll      = "ze-container:delete-image-all"
	wireDeleteVolume        = "ze-container:delete-volume"
	wireClearLayer          = "ze-container:clear-layer"
	// leafValue is the leaf of every image command node that takes the
	// word after the node's keyword, and of the restart's.
	leafValue = "value"
	// instanceKeyword is the volume delete's second leaf, and the keyword
	// an operator types before it.
	instanceKeyword        = "instance"
	shapeDocument          = "doc"
	shapeTable             = "tab"
	keyImages              = "images"
	keyVolumes             = "volumes"
	fixCreateImage         = "ze create container image reference REFERENCE"
	fixUpdateImage         = "ze update container image name NAME"
	fixUpdateImageRollback = "ze update container image rollback name NAME"
	fixDeleteImage         = "ze delete container image digest DIGEST"
	fixDeleteVolume        = "ze delete container volume name VOLUME instance NAME"
	fixClearLayer          = "ze clear container layer name NAME"
	fixShowImageList       = "ze show container image list"
)

// fetchCommandTimeoutSeconds is the bound the fetch and the update declare
// (rpc.CommandDecl.Timeout): one hour, the ceiling the protocol allows, since
// a fetch of a large image over a slow link takes minutes.
const fetchCommandTimeoutSeconds = rpc.CommandTimeoutCeilingSeconds

// imageCommandDecls are the image commands this plugin answers (SDK Stage
// 1), in the order of the operator surface's command table. commandDecls
// declares them after the restart, so the registration and the engine entry
// declare the same list.
//
// The fetch and the update run for minutes, and a plugin command is bounded
// at 30 seconds unless it declares its own bound, so those two declare
// fetchCommandTimeoutSeconds.
func imageCommandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      cmdShowImageList,
			ShortHelp: "Show the images in the store, the fetches in flight and the fetches that failed.",
			// The rows are under "images" (handleShowImageList).
			Shape:   shapeTable,
			Columns: []string{"reference", "digest", "size", "fetched", keyState, "received", "used-by", "error", "code"},
		},
		{
			Name:      cmdShowStore,
			ShortHelp: "Show the image store's place, its space and its writable layers.",
			// One document; its layers are a row set inside it.
			Shape: shapeDocument,
		},
		{
			Name:      cmdShowVolumeList,
			ShortHelp: "Show the stored volumes, their size and their use.",
			// The rows are under "volumes" (handleShowVolumeList).
			Shape:   shapeTable,
			Columns: []string{"instance", keyName, "size", "used", keyState},
		},
		{
			Name:      cmdCreateImage,
			ShortHelp: "Fetch an image into the store and start the containers that wait for it.",
			Args:      []string{"<image>"},
			Shape:     shapeDocument,
			Timeout:   fetchCommandTimeoutSeconds,
		},
		{
			Name:      cmdUpdateImage,
			ShortHelp: "Fetch the named container's image again and move it to a new digest.",
			Args:      []string{containerPlaceholder},
			Shape:     shapeDocument,
			Timeout:   fetchCommandTimeoutSeconds,
		},
		{
			Name:      cmdUpdateImageRollback,
			ShortHelp: "Return the named container to its previous image and its writes.",
			Args:      []string{containerPlaceholder},
			Shape:     shapeDocument,
		},
		{
			Name:      cmdDeleteImage,
			ShortHelp: "Delete the stored image a digest names, unless a container holds it.",
			Args:      []string{"<digest>"},
			Shape:     shapeDocument,
		},
		{
			Name:      cmdDeleteImageAll,
			ShortHelp: "Delete every stored image no configured container holds.",
			Shape:     shapeDocument,
		},
		{
			Name:      cmdDeleteVolume,
			ShortHelp: "Delete a stored volume the configuration no longer declares.",
			Args:      []string{"<volume>", instanceKeyword, containerPlaceholder},
			Shape:     shapeDocument,
		},
		{
			Name:      cmdClearLayer,
			ShortHelp: "Empty the named container's writable layer.",
			Args:      []string{containerPlaceholder},
			Shape:     shapeDocument,
		},
	}
}

// imageCommandRPCs are the proxies the YANG command nodes bind: each forwards
// its command to this plugin's process, internal or forked. A command whose
// node declares leaves forwards the values bound to them (forwardLeaves).
func imageCommandRPCs() []pluginserver.RPCRegistration {
	return []pluginserver.RPCRegistration{
		{WireMethod: wireShowImageList, Handler: forwardToPlugin(cmdShowImageList), PluginCommand: cmdShowImageList},
		{WireMethod: wireShowStore, Handler: forwardToPlugin(cmdShowStore), PluginCommand: cmdShowStore},
		{WireMethod: wireShowVolumeList, Handler: forwardToPlugin(cmdShowVolumeList), PluginCommand: cmdShowVolumeList},
		{WireMethod: wireCreateImage, Handler: forwardLeaves(cmdCreateImage), PluginCommand: cmdCreateImage},
		{WireMethod: wireUpdateImage, Handler: forwardLeaves(cmdUpdateImage), PluginCommand: cmdUpdateImage},
		{WireMethod: wireUpdateImageRollback, Handler: forwardLeaves(cmdUpdateImageRollback), PluginCommand: cmdUpdateImageRollback},
		{WireMethod: wireDeleteImage, Handler: forwardLeaves(cmdDeleteImage), PluginCommand: cmdDeleteImage},
		{WireMethod: wireDeleteImageAll, Handler: forwardToPlugin(cmdDeleteImageAll), PluginCommand: cmdDeleteImageAll},
		{WireMethod: wireDeleteVolume, Handler: forwardLeaves(cmdDeleteVolume), PluginCommand: cmdDeleteVolume},
		{WireMethod: wireClearLayer, Handler: forwardLeaves(cmdClearLayer), PluginCommand: cmdClearLayer},
	}
}

// forwardToPlugin answers the proxy of pluginCommand, whose node declares no
// leaf: the dispatcher refused any word typed after it, so the judged tokens
// are forwarded as they are.
func forwardToPlugin(pluginCommand string) pluginserver.Handler {
	return func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		return forwardArgs(ctx, pluginCommand, validated.Tokens())
	}
}

// forwardLeaves answers the proxy of pluginCommand, whose node declares the
// leaves forwardedArgs reads: it forwards the values the dispatcher bound to
// them, never the words as typed, so the plugin's process reads each value at
// a fixed place whatever order the operator typed the leaves in.
func forwardLeaves(pluginCommand string) pluginserver.Handler {
	return func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args, refusal := forwardedArgs(pluginCommand, validated)
		if refusal != nil {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		return forwardArgs(ctx, pluginCommand, args)
	}
}

// forwardArgs forwards pluginCommand with args to this plugin's process.
//
// It MUST forward, never dispatch: dispatching the same command string would
// route it straight back to the proxy and recurse.
func forwardArgs(ctx *pluginserver.CommandContext, pluginCommand string, args []string) (*plugin.Response, error) {
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			pluginCommand+" was not run: the daemon's command dispatcher is not available",
			"the command is answered by the container plugin's process, and nothing can forward it there while the daemon starts or stops",
			exampleShowDoctor,
		)), nil
	}
	return dispatcher.ForwardToPlugin(ctx, pluginCommand, args, ctx.PeerSelector())
}

// forwardedArgs answers the words the proxy of pluginCommand forwards: the
// value bound to the leaf value and, for the volume delete, the instance
// keyword and the value bound to that leaf. The keyword travels with the
// second value because the daemon judges the forwarded words again against
// the node's leaves (routeToProcess), as it judged the operator's line.
//
// The dispatcher refuses a line that leaves a mandatory leaf unbound before
// any proxy runs, so a refusal here is a Ze defect, named as one.
func forwardedArgs(pluginCommand string, validated command.ValidatedArgs) ([]string, *opererr.Error) {
	value, found := validated.Value(leafValue)
	if !found {
		return nil, unboundLeaf(pluginCommand, leafValue)
	}
	if pluginCommand != cmdDeleteVolume {
		return []string{value}, nil
	}
	instance, found := validated.Value(instanceKeyword)
	if !found {
		return nil, unboundLeaf(pluginCommand, instanceKeyword)
	}
	return []string{value, instanceKeyword, instance}, nil
}

// unboundLeaf is the refusal of a proxy that finds leaf unbound.
func unboundLeaf(pluginCommand, leaf string) *opererr.Error {
	return opererr.New(
		pluginCommand+" was not run: no value was bound to its "+leaf+" leaf",
		"the daemon binds every mandatory leaf of the command before its proxy runs, so a line that reaches the proxy without one is a Ze defect",
		exampleShowDoctor,
	)
}

// imageCommandHandler answers one image command in the plugin's process.
type imageCommandHandler func(ctx context.Context, operations ImageOperations, args []string) (any, error)

// imageCommandHandlers maps each image command to its handler. handleCommand
// looks a command up here, so a declared command with no entry is refused as
// unknown, never answered.
var imageCommandHandlers = map[string]imageCommandHandler{
	cmdShowImageList:       handleShowImageList,
	cmdShowStore:           handleShowStore,
	cmdShowVolumeList:      handleShowVolumeList,
	cmdCreateImage:         handleCreateImage,
	cmdUpdateImage:         handleUpdateImage,
	cmdUpdateImageRollback: handleUpdateImageRollback,
	cmdDeleteImage:         handleDeleteImage,
	cmdDeleteImageAll:      handleDeleteImageAll,
	cmdDeleteVolume:        handleDeleteVolume,
	cmdClearLayer:          handleClearLayer,
}

// runImageCommand answers one image command: it finds the store's
// operations, refusing when the build has none, and runs the handler.
func runImageCommand(ctx context.Context, sup *supervisor, name string, handler imageCommandHandler, args []string) (string, any, error) {
	if sup.store == nil {
		return rpc.StatusError, nil, opererr.New(
			name+" was not run: this build has no image store",
			"no image store package registered its store, so no image is fetched, listed or removed",
			exampleShowDoctor,
		)
	}
	// A functional-test daemon that names the fixture store runs a store with
	// no image command (storeseam_zetest.go).
	operations, ok := sup.store.(ImageOperations)
	if !ok {
		return rpc.StatusError, nil, opererr.New(
			name+" was not run: the image store of this build answers no image command",
			"the store that runs the containers holds a fixed image and fetches nothing",
			exampleShowDoctor,
		)
	}
	answer, err := handler(ctx, operations, args)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, answer, nil
}

func handleShowImageList(ctx context.Context, operations ImageOperations, _ []string) (any, error) {
	rows, err := operations.ListImages(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{keyImages: rows}, nil
}

func handleShowStore(ctx context.Context, operations ImageOperations, _ []string) (any, error) {
	return operations.StoreTotals(ctx)
}

func handleShowVolumeList(ctx context.Context, operations ImageOperations, _ []string) (any, error) {
	rows, err := operations.ListVolumes(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{keyVolumes: rows}, nil
}

func handleCreateImage(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	reference, err := forwardedValue(cmdCreateImage, fixCreateImage, args)
	if err != nil {
		return nil, err
	}
	return operations.FetchImage(ctx, reference)
}

func handleUpdateImage(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	instance, err := forwardedValue(cmdUpdateImage, fixUpdateImage, args)
	if err != nil {
		return nil, err
	}
	return operations.UpdateImage(ctx, instance)
}

func handleUpdateImageRollback(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	instance, err := forwardedValue(cmdUpdateImageRollback, fixUpdateImageRollback, args)
	if err != nil {
		return nil, err
	}
	return operations.RollbackImage(ctx, instance)
}

func handleDeleteImage(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	digest, err := forwardedValue(cmdDeleteImage, fixDeleteImage, args)
	if err != nil {
		return nil, err
	}
	return operations.DeleteImage(ctx, digest)
}

func handleDeleteImageAll(ctx context.Context, operations ImageOperations, _ []string) (any, error) {
	return operations.DeleteAllImages(ctx)
}

func handleDeleteVolume(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	volume, instance, err := forwardedVolume(args)
	if err != nil {
		return nil, err
	}
	return operations.DeleteVolume(ctx, instance, volume)
}

func handleClearLayer(ctx context.Context, operations ImageOperations, args []string) (any, error) {
	instance, err := forwardedValue(cmdClearLayer, fixClearLayer, args)
	if err != nil {
		return nil, err
	}
	return operations.ClearLayer(ctx, instance)
}

// forwardedValue answers the one word the proxy of a one-leaf command
// forwards (forwardedArgs): the value the dispatcher bound to the leaf. The
// word is read at its place, never looked for after a keyword, so a value
// spelled like a keyword (a container called "name") is still a value.
func forwardedValue(pluginCommand, fix string, args []string) (string, error) {
	if len(args) == 1 {
		return args[0], nil
	}
	return "", forwardFault(pluginCommand, fix, args)
}

// forwardedVolume answers the volume and the container the proxy of the
// volume delete forwards (forwardedArgs): the volume, the instance keyword,
// then the container, each read at its place.
func forwardedVolume(args []string) (volume, instance string, err error) {
	if len(args) != 3 {
		return "", "", forwardFault(cmdDeleteVolume, fixDeleteVolume, args)
	}
	if args[1] != instanceKeyword {
		return "", "", forwardFault(cmdDeleteVolume, fixDeleteVolume, args)
	}
	return args[0], args[2], nil
}

// forwardFault refuses a command that arrived with other words than its
// proxy forwards. The proxy forwards only the values bound to the command's
// leaves, at fixed places, so any other shape is a Ze defect; the words are
// not quoted back, and their count is enough to find it.
func forwardFault(pluginCommand, fix string, args []string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(pluginCommand).Str(" was not run: it arrived with ").Int(int64(len(args))).Str(" words, not the values its proxy forwards")
	return opererr.New(
		problem.String(),
		"the daemon's proxy forwards the values bound to the command's leaves at fixed places, so any other words are a Ze defect",
		fix,
	)
}
