package harness

import (
	"encoding/json"
	"errors"
	"path"

	"github.com/pelletier/go-toml/v2"
	"vaibe-os/cli/internal/entity"
)

func renderSettings(profile profile, servers map[string]any, rules []string, files map[string]entity.HarnessFile) error {
	settings := make(map[string]any)
	if len(rules) > 0 {
		settings["instructions"] = rules
	}
	if len(servers) > 0 {
		settings[profile.serverKey] = servers
	}
	if len(settings) == 0 {
		return nil
	}
	var data []byte
	var err error
	if path.Ext(profile.settings) == ".toml" {
		data, err = toml.Marshal(settings)
	} else {
		data, err = json.MarshalIndent(settings, "", "  ")
		data = append(data, '\n')
	}
	if err != nil {
		return err
	}
	files[profile.settings] = entity.HarnessFile{Content: data}
	return nil
}

func mcpConfig(name string, data []byte) (any, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var config struct {
		Command string
		Args    []string
		Env     map[string]string
		Cwd     string
		URL     string
		Headers map[string]string
		Type    string
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if (config.Command == "") == (config.URL == "") {
		return nil, errors.New("expected exactly one of command or url")
	}

	switch name {
	case "cursor":
		return raw, nil
	case "kimi":
		if config.Type == "sse" {
			raw["transport"] = "sse"
		}
		delete(raw, "type")
		return raw, nil
	case "claude", "kodik":
		if config.URL != "" && config.Type == "" {
			raw["type"] = "http"
		}
		return raw, nil
	case "qwen":
		if config.URL != "" && config.Type != "sse" {
			delete(raw, "url")
			raw["httpUrl"] = config.URL
		}
		delete(raw, "type")
		return raw, nil
	case "codex":
		if config.Command != "" {
			return struct {
				Command string            `toml:"command"`
				Args    []string          `toml:"args,omitempty"`
				Env     map[string]string `toml:"env,omitempty"`
				Cwd     string            `toml:"cwd,omitempty"`
			}{config.Command, config.Args, config.Env, config.Cwd}, nil
		}
		if config.Type == "sse" {
			return nil, errors.New("Codex requires a Streamable HTTP endpoint for remote MCP")
		}
		return struct {
			URL     string            `toml:"url"`
			Headers map[string]string `toml:"http_headers,omitempty"`
		}{config.URL, config.Headers}, nil
	default:
		if config.Command != "" {
			server := map[string]any{"type": "local", "command": append([]string{config.Command}, config.Args...)}
			if len(config.Env) > 0 {
				server["environment"] = config.Env
			}
			return server, nil
		}
		server := map[string]any{"type": "remote", "url": config.URL}
		if len(config.Headers) > 0 {
			server["headers"] = config.Headers
		}
		return server, nil
	}
}
