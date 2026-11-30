package repository

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
)

const (
	kiloSettings = ".kilo/kilo.json"
	kiloSnapshot = ".vaibe/var/harnesses/kilo/settings.json"
)

type kiloMerge struct {
	content  []byte
	snapshot []byte
}

func mergeKiloSettings(workspace *os.Root, current, desired []byte, previous map[string]string) (kiloMerge, error) {
	settings, err := kiloObject(current)
	if err != nil {
		return kiloMerge{}, err
	}
	before := maps.Clone(settings)
	managed := make(map[string]any)
	generated, err := kiloObject(desired)
	if err != nil {
		return kiloMerge{}, err
	}
	old := make(map[string]any)
	if hash, tracked := previous[kiloSnapshot]; tracked {
		snapshot, err := readNative(workspace, kiloSnapshot)
		if err != nil {
			return kiloMerge{}, err
		}
		if digest(snapshot) != hash {
			return kiloMerge{}, fmt.Errorf("generated settings snapshot was modified")
		}
		old, err = kiloObject(snapshot)
		if err != nil {
			return kiloMerge{}, err
		}
	} else if hash, tracked := previous[kiloSettings]; tracked {
		if digest(current) == hash {
			old = maps.Clone(settings)
		} else {
			var paths []any
			for filename := range previous {
				if strings.HasPrefix(filename, ".kilo/rules/") {
					paths = append(paths, filename)
				}
			}
			old["instructions"] = paths
		}
	}

	existingRules, err := kiloInstructions(settings)
	if err != nil {
		return kiloMerge{}, err
	}
	oldRules, err := kiloInstructions(old)
	if err != nil {
		return kiloMerge{}, err
	}
	newRules, err := kiloInstructions(generated)
	if err != nil {
		return kiloMerge{}, err
	}
	if len(oldRules) > 0 || len(newRules) > 0 {
		existingRules = slices.DeleteFunc(existingRules, func(rule string) bool {
			return slices.Contains(oldRules, rule) && !slices.Contains(newRules, rule)
		})
		var managedRules []string
		for _, rule := range newRules {
			if slices.Contains(oldRules, rule) || !slices.Contains(existingRules, rule) {
				managedRules = append(managedRules, rule)
			}
			if !slices.Contains(existingRules, rule) {
				existingRules = append(existingRules, rule)
			}
		}
		if len(managedRules) > 0 {
			managed["instructions"] = managedRules
		}
		if len(existingRules) == 0 {
			delete(settings, "instructions")
		} else {
			settings["instructions"] = existingRules
		}
	}

	servers, err := kiloServers(settings)
	if err != nil {
		return kiloMerge{}, err
	}
	oldServers, err := kiloServers(old)
	if err != nil {
		return kiloMerge{}, err
	}
	newServers, err := kiloServers(generated)
	if err != nil {
		return kiloMerge{}, err
	}
	if len(oldServers) > 0 || len(newServers) > 0 {
		for name, server := range oldServers {
			if _, needed := newServers[name]; !needed && reflect.DeepEqual(servers[name], server) {
				delete(servers, name)
			}
		}
		managedServers := make(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(newServers)) {
			server := newServers[name]
			existing, found := servers[name]
			if found && !reflect.DeepEqual(existing, server) && !reflect.DeepEqual(existing, oldServers[name]) {
				return kiloMerge{}, fmt.Errorf("MCP server %q conflicts with an existing or modified entry", name)
			}
			if !found || reflect.DeepEqual(existing, oldServers[name]) {
				managedServers[name] = server
			}
			servers[name] = server
		}
		if len(managedServers) > 0 {
			managed["mcp"] = managedServers
		}
		if len(servers) == 0 {
			delete(settings, "mcp")
		} else {
			settings["mcp"] = servers
		}
	}

	snapshot, err := json.MarshalIndent(managed, "", "  ")
	if err != nil {
		return kiloMerge{}, err
	}
	result := kiloMerge{snapshot: append(snapshot, '\n')}
	if len(settings) == 0 {
		if len(before) == 0 {
			result.content = current
		}
		return result, nil
	}
	priorJSON, err := json.Marshal(before)
	if err != nil {
		return kiloMerge{}, err
	}
	updatedJSON, err := json.Marshal(settings)
	if err != nil {
		return kiloMerge{}, err
	}
	if bytes.Equal(priorJSON, updatedJSON) {
		result.content = current
		return result, nil
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return kiloMerge{}, err
	}
	result.content = append(data, '\n')
	return result, nil
}

func kiloObject(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return make(map[string]any), nil
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("expected a valid JSON object")
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return object, nil
}

func kiloInstructions(settings map[string]any) ([]string, error) {
	if settings["instructions"] == nil {
		return nil, nil
	}
	entries, ok := settings["instructions"].([]any)
	if !ok {
		return nil, fmt.Errorf("instructions must be an array of strings")
	}
	rules := make([]string, 0, len(entries))
	for _, entry := range entries {
		rule, ok := entry.(string)
		if !ok {
			return nil, fmt.Errorf("instructions must be an array of strings")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func kiloServers(settings map[string]any) (map[string]any, error) {
	if settings["mcp"] == nil {
		return make(map[string]any), nil
	}
	servers, ok := settings["mcp"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("mcp must be an object")
	}
	return maps.Clone(servers), nil
}
