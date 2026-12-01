package network

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
)

type relayContact struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Summary       string `json:"summary,omitempty"`
	SigningKey    string `json:"signing_key"`
	EncryptionKey string `json:"encryption_key"`
}

func RelayContact(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network relay contact")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	name, summary, err := (repository.Instances{}).NetworkProfile(instance.root)
	if err != nil {
		return err
	}
	signing, encryption, err := instance.identity.PublicKeys()
	if err != nil {
		return err
	}
	return printLink(cmd.Writer, "contact", "peer", relayContact{
		ID: instance.service.ID, Name: name, Summary: summary, SigningKey: signing, EncryptionKey: encryption,
	})
}

func RelayConnect(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe network relay connect <contact-link>")
	}
	var contact relayContact
	if err := readLink(cmd.Args().First(), "contact", "peer", &contact); err != nil {
		return err
	}
	if !driver.ValidID(contact.ID) || strings.TrimSpace(contact.Name) == "" || len(contact.Name) > 256 ||
		len(contact.Summary) > 2000 || driver.ValidateKeys(contact.SigningKey, contact.EncryptionKey) != nil {
		return errors.New("invalid peer contact")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if instance.relay == "" {
		return errors.New("join a coordinator first")
	}
	if contact.ID == instance.service.ID {
		return errors.New("cannot add this instance as a peer")
	}
	repo := repository.Instances{}
	unlock, err := repo.Lock(instance.root)
	if err != nil {
		return err
	}
	defer unlock()
	err = repo.AddNetworkPeer(instance.root, contact.ID, repository.NetworkPeer{
		Name: contact.Name, Summary: contact.Summary, SigningKey: contact.SigningKey, EncryptionKey: contact.EncryptionKey, ViaRelay: true,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Added %s as a coordinator peer.\n", contact.Name)
	return err
}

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
