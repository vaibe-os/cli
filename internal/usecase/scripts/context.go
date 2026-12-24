package scripts

import (
	"context"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
)

type Reader interface {
	Get(context.Context, string, string, string) (any, error)
}
type Manifest func(string) (map[string]any, error)
type Record = map[string]any

var alias = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var taskName = regexp.MustCompile(`^([0-9]{3,})-.+$`)
var segment = regexp.MustCompile(`^[a-zA-Z0-9]+([._-][a-zA-Z0-9]+)*$`)
var number = regexp.MustCompile(`^[1-9][0-9]*$`)

func read(m Record, k string) string     { s, _ := m[k].(string); return s }
func manifest(m Record, k string) Record { v, _ := m[k].(Record); return v }

func Links(dir, provider string, load Manifest) ([]Record, error) {
	bad := errors.New("invalid_or_unreadable_manifest")
	parts := strings.Split(dir, "/")
	if len(parts) != 4 || parts[0] != "projects" || parts[2] != "tasks" || path.Clean(dir) != dir {
		return nil, bad
	}
	match := taskName.FindStringSubmatch(parts[3])
	if match == nil {
		return nil, bad
	}
	task, e := load(dir + "/vaibe.yaml")
	if e != nil || read(manifest(task, "schema"), "kind") != "Task" || read(task, "project") != parts[1] || read(task, "id") != match[1] {
		return nil, bad
	}
	links, ok := task["external_links"].([]any)
	if !ok && task["external_links"] != nil {
		return nil, bad
	}
	result := []Record{}
	if len(links) == 0 {
		return result, nil
	}
	project, e := load(path.Join("projects", parts[1], "vaibe.yaml"))
	if e != nil || read(manifest(project, "schema"), "kind") != "Project" {
		return nil, bad
	}
	sources := manifest(project, "external_sources")
	seen := map[[3]string]bool{}
	for i, v := range links {
		l, _ := v.(Record)
		a := read(l, "source")
		id := read(l, "id")
		s := manifest(sources, a)
		if !alias.MatchString(a) || s == nil || read(s, "provider") == "" {
			result = append(result, Record{"position": i + 1, "source": a, "id": id, "error": "unknown_source"})
			continue
		}
		if p := read(s, "provider"); p != "gitlab" && p != "youtrack" {
			result = append(result, Record{"source": a, "id": id, "error": "unsupported_provider"})
			continue
		}
		if read(s, "provider") != provider {
			continue
		}
		host, proj := read(s, "host"), read(s, "project")
		if host == "" || proj == "" || id == "" {
			result = append(result, Record{"source": a, "id": id, "error": "incomplete_source_or_link"})
			continue
		}
		key := [3]string{host, proj, id}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, Record{"source": a, "id": id, "host": host, "project": proj})
	}
	return result, nil
}

// Only the selected task's links can be requested. No script-provided URL
// or secret is accepted by the HTTP capability.
func Fetch(ctx context.Context, reader Reader, provider string, item Record) Record {
	id, proj := read(item, "id"), read(item, "project")
	invalid := Record{"error": "invalid_binding_or_id"}
	if len(id) > 160 {
		return invalid
	}
	var endpoint string
	switch provider {
	case "gitlab":
		if !strings.Contains(proj, "/") || !number.MatchString(id) {
			return invalid
		}
		for _, part := range strings.Split(proj, "/") {
			if !segment.MatchString(part) || strings.HasSuffix(strings.ToLower(part), ".git") || strings.HasSuffix(strings.ToLower(part), ".atom") {
				return invalid
			}
		}
		endpoint = "/api/v4/projects/" + url.PathEscape(proj) + "/issues/" + id
	case "youtrack":
		if !validProject(proj) || !strings.HasPrefix(id, proj+"-") || !number.MatchString(strings.TrimPrefix(id, proj+"-")) {
			return invalid
		}
		endpoint = "/api/issues/" + id + issueFields
	default:
		return invalid
	}
	data, e := reader.Get(ctx, provider, read(item, "host"), endpoint)
	if e != nil {
		return Record{"error": e.Error()}
	}
	return Record{"data": data}
}
