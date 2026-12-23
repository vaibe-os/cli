package network

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"syscall"

	"vaibe-os/cli/internal/adapters/repository"
)

type Connections struct {
	Peers       map[string]peerView
	Initialized bool
	Running     bool
	Managed     bool
}

// InspectConnections reads the current network without initializing it or migrating local state.
func InspectConnections(ctx context.Context, root string) (Connections, error) {
	var result Connections
	client, err := readTeamClient(root, repository.InspectNetworkState)
	if err != nil {
		return result, err
	}
	if client != nil {
		result.Initialized, result.Managed = true, true
		err = client.request(ctx, "/v1/team/mail", teamRequest{Action: "peers"}, &result.Peers)
		return result, err
	}
	config, err := (repository.Instances{}).Network(root)
	if err != nil || config == nil || config.ID == "" {
		return result, err
	}
	result.Initialized = true
	result.Running, err = daemonRunning(ctx, daemonStatePath(root))
	if err != nil {
		return result, err
	}
	instance, err := openRuntimeForInspection(root)
	if errors.Is(err, os.ErrNotExist) {
		// Network init writes an identity before a mailbox exists.
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer instance.store.Close()
	result.Peers = instance.peerViews()
	return result, nil
}

func openRuntimeForInspection(root string) (*runtime, error) {
	return openRuntimeWithAccess(root, repository.InspectNetworkStore, repository.InspectNetworkState)
}

func daemonRunning(ctx context.Context, path string) (bool, error) {
	err := controlDaemon(ctx, path, http.MethodGet)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return false, nil
	}
	return err == nil, err
}

// IsRelayInvitation validates an invitation before a setup workflow starts any process.
func IsRelayInvitation(link string) (bool, error) {
	parsed, err := url.Parse(link)
	if err == nil && parsed.Scheme == "vaibe" && parsed.Host == "relay" {
		_, err := decodeRelayInvite(link)
		return true, err
	}
	_, err = decodeInvite(link)
	return false, err
}
