package network

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func TestManagedRelayAddressOverrides(t *testing.T) {
	root := t.TempDir()
	paths := repository.ResolveRelayPaths(root, "")
	must(t, os.MkdirAll(paths.State, 0o700))
	configure := func(args ...string) error {
		cmd := &cli.Command{
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "listen"},
				&cli.StringFlag{Name: "endpoint", Sources: cli.EnvVars("VAIBE_RELAY_ENDPOINT")},
			},
			Action: func(_ context.Context, cmd *cli.Command) error {
				_, err := configureManagedRelay(paths, cmd)
				return err
			},
		}
		return cmd.Run(t.Context(), append([]string{"relay"}, args...))
	}

	t.Setenv("VAIBE_RELAY_ENDPOINT", "https://relay.example")
	must(t, configure("--listen", "0.0.0.0:8434"))
	first, err := loadRelay(paths)
	must(t, err)
	if first.Listen != "0.0.0.0:8434" || first.Endpoint != "https://relay.example" {
		t.Fatalf("unexpected first configuration: %+v", first)
	}

	must(t, configure("--endpoint", "https://other.example/"))
	updated, err := loadRelay(paths)
	must(t, err)
	if updated.ID != first.ID || updated.Listen != first.Listen || updated.Endpoint != "https://other.example" {
		t.Fatalf("unexpected updated configuration: %+v", updated)
	}

	if err := configure("--listen", "invalid"); err == nil {
		t.Fatal("invalid listen address was accepted")
	}
	persisted, err := loadRelay(paths)
	must(t, err)
	if persisted != updated {
		t.Fatalf("invalid override modified the manifest: %+v", persisted)
	}

	manifest := filepath.Join(root, "vaibe.yaml")
	instance := []byte("schema: {kind: Instance, version: 1.0}\nname: retained\n")
	must(t, os.WriteFile(manifest, instance, 0o600))
	if err := configure("--endpoint", "https://other.example"); err == nil {
		t.Fatal("overwriting an instance manifest was allowed")
	}
	data, err := os.ReadFile(manifest)
	must(t, err)
	if string(data) != string(instance) {
		t.Fatalf("instance manifest was modified: %s", data)
	}
}
