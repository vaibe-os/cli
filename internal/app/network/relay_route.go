package network

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func RelayRoute(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe network relay route [--direct] <peer-name-or-id>")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	repo := repository.Instances{}
	unlock, err := repo.Lock(root)
	if err != nil {
		return err
	}
	defer unlock()
	config, err := repo.Network(root)
	if err != nil {
		return err
	}
	if config == nil {
		return errors.New("initialize the network first")
	}
	peer := cmd.Args().First()
	id := ""
	if _, found := config.Peers[peer]; found {
		id = peer
	} else {
		for key, value := range config.Peers {
			if strings.EqualFold(value.Name, peer) {
				if id != "" {
					return errors.New("multiple peers use that name; use the peer ID")
				}
				id = key
			}
		}
	}
	if id == "" {
		return errors.New("unknown peer; run vaibe network peers")
	}
	direct := cmd.Bool("direct")
	if err := repo.RouteNetworkPeer(root, id, !direct); err != nil {
		return err
	}
	label := "coordinator"
	if direct {
		label = "direct connection"
	}
	_, err = fmt.Fprintf(cmd.Writer, "Peer %s now uses the %s.\n", peer, label)
	return err
}
