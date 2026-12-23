package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

const teamDefaultListen = "127.0.0.1:8435"

type teamEndpoint struct {
	ID          string            `json:"id" yaml:"id"`
	Endpoint    string            `json:"endpoint" yaml:"endpoint"`
	Fingerprint string            `json:"fingerprint" yaml:"fingerprint"`
	Relay       *driver.TeamRelay `json:"relay,omitempty" yaml:"relay,omitempty"`
}

type teamServerConfig struct {
	teamEndpoint `yaml:",inline"`
	Listen       string `json:"listen" yaml:"listen"`
}

type teamLink struct {
	teamEndpoint
	Token string `json:"token"`
}

type teamClientConfig struct {
	teamEndpoint      `yaml:",inline"`
	entity.TeamDevice `yaml:",inline"`
	Secret            string `json:"secret" yaml:"secret"`
}

type teamEnrollment struct {
	Token  string `json:"token"`
	Device string `json:"device"`
	Secret string `json:"secret"`
}

func teamFile(root, filename string) string {
	return filepath.Join(root, repository.NetworkDirectory, "team-"+filename+".yaml")
}

func teamRead(path string, value any) error {
	return repository.ReadLegacyNetworkState(path, teamStateKind(value), strings.TrimSuffix(path, ".yaml")+".json", value)
}

func teamStateKind(value any) string {
	switch value.(type) {
	case *teamServerConfig, teamServerConfig:
		return "TeamServer"
	default:
		return "TeamDevice"
	}
}

func TeamInit(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe team init [--listen ADDRESS] [--endpoint HTTPS_ORIGIN]")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	unlock, err := (repository.Instances{}).Lock(instance.root)
	if err != nil {
		return err
	}
	defer unlock()
	cfg := teamServerConfig{teamEndpoint: teamEndpoint{ID: instance.service.ID}, Listen: teamDefaultListen}
	path := teamFile(instance.root, "server")
	fresh, err := instance.readTeamServer(ctx, &cfg)
	if err != nil {
		return err
	}
	if cfg.Relay != nil {
		return errors.New("this mailbox uses a relay; run vaibe team serve")
	}
	if cfg.ID != instance.service.ID {
		return errors.New("team configuration belongs to a different instance")
	}
	if cmd.IsSet("listen") {
		cfg.Listen = cmd.String("listen")
	}
	if err := validateListen(cfg.Listen); err != nil {
		return err
	}
	if cmd.IsSet("endpoint") {
		cfg.Endpoint = cmd.String("endpoint")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://" + cfg.Listen
	}
	cfg.Endpoint, err = driver.Endpoint(cfg.Endpoint)
	if err != nil {
		return err
	}
	dir := filepath.Join(instance.root, repository.NetworkDirectory, "team-tls")
	config, err := teamTLS(dir, cfg.ID, fresh)
	if err != nil {
		return err
	}
	fingerprint := driver.Fingerprint(config.Certificates[0].Leaf)
	if cfg.Fingerprint != "" && cfg.Fingerprint != fingerprint {
		return errors.New("team TLS certificate differs from the configured fingerprint")
	}
	cfg.Fingerprint = fingerprint
	if err := repository.WriteNetworkState(path, "TeamServer", cfg); err != nil {
		return err
	}
	if err := instance.store.EnableTeam(ctx); err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, cfg.Endpoint)
	return nil
}

// Do not generate a new identity or route after losing an active server's state.
func (instance *runtime) readTeamServer(ctx context.Context, cfg *teamServerConfig) (fresh bool, err error) {
	err = teamRead(teamFile(instance.root, "server"), cfg)
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	enabled, err := instance.store.TeamEnabled(ctx)
	if err != nil {
		return false, err
	}
	if enabled {
		return false, errors.New("team server configuration missing; restore team-server.yaml")
	}
	return true, nil
}

func openTeamServer(ctx context.Context) (*runtime, teamServerConfig, error) {
	var cfg teamServerConfig
	root, err := instanceRoot()
	if err != nil {
		return nil, cfg, err
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return nil, cfg, err
	}
	enabled, err := instance.store.TeamEnabled(ctx)
	if err == nil && enabled {
		err = teamRead(teamFile(instance.root, "server"), &cfg)
	}
	switch {
	case err == nil && enabled && cfg.ID == instance.service.ID:
		if err = cfg.validateServer(instance); err == nil {
			return instance, cfg, nil
		}
	case err == nil || errors.Is(err, os.ErrNotExist):
		err = errors.New("team server is not initialized in this checkout; run vaibe team serve on the relay-connected server")
	}
	instance.store.Close()
	return nil, cfg, err
}

func TeamServe(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe team serve")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	return runRelayTeamDaemon(ctx, root, func(ctx context.Context, ready func() error) error {
		return serveRelayTeam(ctx, cmd, root, ready)
	})
}

func teamServe(ctx context.Context, cmd *cli.Command, ready func() error) error {
	instance, cfg, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	instance.store.Close()
	if cfg.Relay != nil {
		return errors.New("this mailbox uses a relay; run vaibe team serve")
	}
	dir := filepath.Join(instance.root, repository.NetworkDirectory, "team-tls")
	config, err := loadTLS(dir, cfg.ID, driver.TLSFiles{})
	if err != nil {
		return err
	}
	if driver.Fingerprint(config.Certificates[0].Leaf) != cfg.Fingerprint {
		return errors.New("team TLS certificate differs from the configured fingerprint")
	}
	fmt.Fprintf(cmd.Writer, "Serving the team mailbox on %s.\n", cfg.Listen)
	return driver.ServeTeam(ctx, cfg.Listen, config, teamHandler(instance.root), ready)
}

func TeamInvite(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe team invite <name>")
	}
	return issueTeamInvite(ctx, cmd, entity.TeamMember{ID: uuid.NewString(), Name: strings.TrimSpace(cmd.Args().First())})
}

func TeamInviteDevice(ctx context.Context, cmd *cli.Command) error {
	id := cmd.Args().First()
	if cmd.NArg() != 1 || !driver.ValidID(id) {
		return errors.New("usage: vaibe team invite-device <member-id>")
	}
	return issueTeamInvite(ctx, cmd, entity.TeamMember{ID: id})
}

func issueTeamInvite(ctx context.Context, cmd *cli.Command, member entity.TeamMember) error {
	instance, cfg, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if len(member.Name) > 256 || (member.Name == "" && cmd.Name == "invite") {
		return errors.New("member display name must contain 1 to 256 bytes")
	}
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	if err := instance.store.TeamInvite(ctx, member, usecase.Digest(token), time.Now().Add(15*time.Minute)); err != nil {
		return err
	}
	host := "team"
	if cfg.Relay != nil {
		host = "team-relay"
	}
	return printLink(cmd.Writer, host, "invite", teamLink{teamEndpoint: cfg.teamEndpoint, Token: token})
}

func TeamJoin(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("specify one valid team invitation link")
	}
	link, err := decodeTeamInvite(cmd.Args().First())
	if err != nil {
		return err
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
	network, err := repo.Network(root)
	if err != nil {
		return err
	}
	if err := link.validateClone(network); err != nil {
		return err
	}
	dir := filepath.Join(root, repository.NetworkDirectory)
	for _, filename := range []string{"identity.yaml", "identity.json"} {
		if _, err := os.Lstat(filepath.Join(dir, filename)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("join from a Git clone without server network keys")
		}
	}
	if err := repo.IgnoreNetwork(root); err != nil {
		return err
	}
	if err := privateDirectory(dir); err != nil {
		return err
	}
	path := teamFile(root, "client")
	client := teamClientConfig{}
	err = teamRead(path, &client)
	if err == nil && client.MemberID != "" {
		return errors.New("this clone already has team device credentials")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && (!client.teamEndpoint.equal(link.teamEndpoint) || !driver.ValidID(client.TeamDevice.ID) || !validToken(client.Secret)) {
		return errors.New("pending team credentials do not match this invitation; restore the original invitation or use a clean clone")
	}
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		client = teamClientConfig{teamEndpoint: link.teamEndpoint, TeamDevice: entity.TeamDevice{ID: uuid.NewString()},
			Secret: base64.RawURLEncoding.EncodeToString(randBytes())}
		// Save before dispatch so a lost response can be retried with the same device.
		if err := repository.WriteNetworkState(path, "TeamDevice", client); err != nil {
			return err
		}
	}
	// GotConn runs only after the inner team's TLS pin is verified. Before
	// that point no enrollment could have reached the mailbox.
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	var device entity.TeamDevice
	if err := client.request(ctx, "/v1/team/enroll", teamEnrollment{Token: link.Token, Device: client.TeamDevice.ID, Secret: client.Secret}, &device); err != nil {
		if fresh && (!connected.Load() || errors.Is(err, entity.ErrTeamAccess)) {
			return errors.Join(err, os.Remove(path))
		}
		return err
	}
	if device.ID != client.TeamDevice.ID || !driver.ValidID(device.MemberID) {
		return errors.New("server returned invalid team device credentials")
	}
	client.TeamDevice = device
	if err := repository.WriteNetworkState(path, "TeamDevice", client); err != nil {
		return err
	}
	return writeJSON(cmd.Writer, device)
}

func teamClient() (*teamClientConfig, error) {
	root, err := instanceRoot()
	if err != nil {
		return nil, err
	}
	return teamClientAt(root)
}

func teamClientAt(root string) (*teamClientConfig, error) {
	return readTeamClient(root, repository.ReadLegacyNetworkState)
}

func readTeamClient(root string, readState stateReader) (*teamClientConfig, error) {
	var client teamClientConfig
	path := teamFile(root, "client")
	err := readState(path, teamStateKind(&client), strings.TrimSuffix(path, ".yaml")+".json", &client)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if client.MemberID == "" {
		return nil, errors.New("complete team enrollment with vaibe network join")
	}
	cfg, err := (repository.Instances{}).Network(root)
	if err != nil {
		return nil, err
	}
	if err := client.teamEndpoint.validateClone(cfg); err != nil {
		return nil, err
	}
	if !driver.ValidID(client.TeamDevice.ID) || !driver.ValidID(client.MemberID) || !validToken(client.Secret) {
		return nil, errors.New("invalid team device configuration for this clone")
	}
	return &client, nil
}

func (client teamClientConfig) request(ctx context.Context, path string, input, result any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	origin := client.Endpoint
	var httpClient *http.Client
	if client.Relay != nil {
		origin = "https://team.invalid"
		httpClient, err = driver.TeamRelayClient(*client.Relay, client.teamEndpoint.ID, client.Fingerprint)
		if err != nil {
			return err
		}
	} else {
		httpClient = driver.TeamClient(client.teamEndpoint.ID, client.Fingerprint)
	}
	defer httpClient.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if path != "/v1/team/enroll" {
		req.SetBasicAuth(client.TeamDevice.ID, client.Secret)
	}
	response, err := httpClient.Do(req)
	if err != nil {
		var endpointError *url.Error
		if errors.As(err, &endpointError) {
			err = endpointError.Err
		}
		return fmt.Errorf("team mailbox unavailable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		// Enrollment carries both a one-time invitation and a new device
		// secret. Never echo a remote error body for this operation.
		if path == "/v1/team/enroll" {
			switch response.StatusCode {
			case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
				return entity.ErrTeamAccess
			}
			return fmt.Errorf("team enrollment failed (HTTP %d)", response.StatusCode)
		}
		reason, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("team mailbox: %s", strings.TrimSpace(string(reason)))
	}
	return json.NewDecoder(response.Body).Decode(result)
}

func TeamMembers(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe team members")
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: "members"}); handled || err != nil {
		return err
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	members, err := instance.store.TeamMembers(ctx, false)
	if err != nil {
		return err
	}
	devices, err := instance.store.TeamDevices(ctx)
	if err != nil {
		return err
	}
	published, err := instance.store.TeamMembers(ctx, true)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, map[string]any{"members": members, "devices": devices, "published_members": published})
}

func TeamPublish(ctx context.Context, cmd *cli.Command) error {
	id := cmd.Args().First()
	if cmd.NArg() != 1 || !driver.ValidID(id) {
		return errors.New("specify one member ID")
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	return instance.store.TeamPublish(ctx, id, !cmd.Bool("off"))
}

func TeamRevoke(ctx context.Context, cmd *cli.Command) error {
	id := cmd.Args().First()
	if cmd.NArg() != 1 || !driver.ValidID(id) {
		return errors.New("specify one team member or device ID")
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	return instance.store.TeamRevoke(ctx, id, cmd.Bool("device"))
}

func TeamAdmin(ctx context.Context, cmd *cli.Command) error {
	id := cmd.Args().First()
	if cmd.NArg() != 1 || !driver.ValidID(id) {
		return errors.New("specify one member ID")
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	return instance.store.TeamAdmin(ctx, id, !cmd.Bool("off"))
}
