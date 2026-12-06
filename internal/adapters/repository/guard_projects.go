package repository

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

var taskDirectory = regexp.MustCompile(`^([0-9]{3,})-(.+)$`)
var resultDirectory = regexp.MustCompile(`^v[1-9][0-9]*$`)

type findings struct {
	guard entity.Guard
	items []entity.GuardFinding
}

func (f *findings) add(file, message string) {
	f.items = append(f.items, entity.GuardFinding{Guard: f.guard.ID, Severity: f.guard.Severity, Path: file, Message: message})
}

func optionalEntries(tree fs.FS, directory string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(tree, directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func checkProjects(ctx context.Context, tree fs.FS, guard entity.Guard) ([]entity.GuardFinding, error) {
	f := findings{guard: guard}
	projects, err := optionalEntries(tree, "projects")
	if err != nil {
		return nil, err
	}
	for _, entry := range projects {
		if err := ctx.Err(); err != nil {
			return f.items, err
		}
		if !entry.IsDir() || entry.Name() == "_archive" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		project := path.Join("projects", entry.Name())
		if err := checkProject(tree, project, &f); err != nil {
			return f.items, err
		}
	}
	return f.items, nil
}

func checkProject(tree fs.FS, project string, f *findings) error {
	if err := checkProjectFiles(tree, project, "Project", f); err != nil {
		return err
	}
	members, err := checkProjectMembers(tree, path.Join(project, "vaibe.yaml"), f)
	if err != nil {
		return err
	}
	for _, name := range []string{"tasks", "meetings", "source-materials", "knowledge-base"} {
		if err := requirePath(tree, path.Join(project, name), true, f); err != nil {
			return err
		}
	}
	seen := make(map[string]string)
	for _, archived := range []bool{false, true} {
		dir := path.Join(project, "tasks")
		if archived {
			dir = path.Join(dir, "000-archive")
		}
		entries, err := optionalEntries(tree, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "000-archive" || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			task := path.Join(dir, entry.Name())
			parts := taskDirectory.FindStringSubmatch(entry.Name())
			var number string
			if len(parts) != 3 || strings.TrimLeft(parts[1], "0") == "" {
				f.add(task, "task directory must have a nonzero number of at least three digits followed by its name")
			} else {
				number = parts[1]
				key := strings.TrimLeft(number, "0")
				if first := seen[key]; first != "" {
					f.add(task, fmt.Sprintf("duplicate task number %s, already used at %s", number, first))
				} else {
					seen[key] = task
				}
			}
			if err := checkTask(tree, task, path.Base(project), number, archived, members, f); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkTask(tree fs.FS, task, project, number string, archived bool, members map[string]bool, f *findings) error {
	if err := checkProjectFiles(tree, task, "Task", f); err != nil {
		return err
	}
	filename := path.Join(task, "vaibe.yaml")
	fields, err := readYAMLFields(tree, filename)
	if err != nil {
		return nil // The file check already reported the manifest.
	}
	id, idOK := fields["id"].(string)
	if !idOK || id != number || number == "" {
		f.add(filename, "id must be a quoted string matching the task directory number")
	}
	if fields["project"] != project {
		f.add(filename, "project must match the owning project directory")
	}
	if strings.TrimSpace(stringField(fields, "priority")) == "" {
		f.add(filename, "priority must be a nonempty string")
	}
	if (fields["status"] == "архивировано") != archived {
		f.add(filename, "archived status must agree with the 000-archive directory")
	}
	if fields["status"] == "выполнена" && (fields["completed"] == nil || fields["result_version"] == nil) {
		f.add(filename, "a delivered task requires completed and result_version")
	}
	if completed, exists := fields["completed"]; exists && completed != nil && !validDate(completed) {
		f.add(filename, "completed must be null or a quoted YYYY-MM-DD date")
	}
	for _, key := range []string{"depends_on", "related_to", "tags"} {
		if value, ok := fields[key]; ok {
			if _, valid := stringList(value); !valid {
				f.add(filename, key+" must be an array of nonempty strings")
			}
		}
	}
	for _, role := range []string{"assignee", "reviewer"} {
		value := fields[role]
		if value == nil && role == "reviewer" {
			continue
		}
		person, ok := value.(string)
		if !ok || strings.TrimSpace(person) == "" {
			f.add(filename, role+" must name one person or agent")
		} else if members != nil && !(role == "assignee" && person == "не назначен") && !members[person] {
			f.add(filename, fmt.Sprintf("%s %q must be listed in the project's members", role, person))
		}
	}
	results := path.Join(task, "results")
	entries, err := optionalEntries(tree, results)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") && (!entry.IsDir() || !resultDirectory.MatchString(entry.Name())) {
			f.add(path.Join(results, entry.Name()), "result must be stored under a version directory vN")
		}
	}
	if version := fields["result_version"]; version != nil {
		name, ok := version.(string)
		switch {
		case ok && name == "inline":
		case ok && resultDirectory.MatchString(name):
			return requirePath(tree, path.Join(results, name), true, f)
		default:
			f.add(filename, "result_version must be null, inline, or a positive version vN")
		}
	}
	return nil
}

func checkProjectFiles(tree fs.FS, folder, kind string, f *findings) error {
	for _, name := range []string{"README.md", "AGENTS.md", "vaibe.yaml"} {
		if err := requirePath(tree, path.Join(folder, name), false, f); err != nil {
			return err
		}
	}
	manifest := path.Join(folder, "vaibe.yaml")
	fields, err := readYAMLFields(tree, manifest)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.add(manifest, fmt.Sprintf("invalid %s manifest: %v", kind, err))
		return nil
	}
	schema, _ := fields["schema"].(map[string]any)
	version := schema["version"]
	if schema["kind"] != kind || (version != 1 && version != 1.0) {
		f.add(manifest, "expected schema.kind "+kind+" and schema.version 1.0")
	}
	for _, key := range []string{"name", "status"} {
		if strings.TrimSpace(stringField(fields, key)) == "" {
			f.add(manifest, key+" must be a nonempty string")
		}
	}
	if !validDate(fields["created"]) {
		f.add(manifest, "created must be a quoted YYYY-MM-DD date")
	}
	if parent := fields["parent"]; kind == "Project" && parent != nil && strings.TrimSpace(stringField(fields, "parent")) == "" {
		f.add(manifest, "parent must be null or a nonempty project directory name")
	}
	readme := path.Join(folder, "README.md")
	if data, err := readRegular(tree, readme); err == nil {
		header, _ := markdownFields(data)
		metadataKeys := []string{"created", "status", "parent", "id", "project", "priority", "assignee", "reviewer", "completed", "result_version", "depends_on", "related_to", "tags"}
		hasMetadata := slices.ContainsFunc(metadataKeys, func(key string) bool { _, exists := header[key]; return exists })
		for _, line := range strings.Split(string(data), "\n") {
			title := strings.ToLower(strings.TrimSpace(line))
			if strings.HasPrefix(title, "## метаданные") || strings.HasPrefix(title, "## metadata") {
				hasMetadata = true
				break
			}
		}
		if hasMetadata {
			f.add(readme, "structured metadata belongs in vaibe.yaml")
		}
	}
	for _, key := range []string{"description", "requirements", "context", "results", "instructions"} {
		if value, ok := fields[key].(string); ok && strings.TrimSpace(value) != "" {
			f.add(manifest, key+" contains prose that belongs in a Markdown file")
		}
	}
	plugins, _ := fields["plugins"].(map[string]any)
	youtrack, _ := plugins["youtrack"].(map[string]any)
	sync, _ := youtrack["sync"].(map[string]any)
	if base, exists := sync["base"]; exists && (youtrack["schema"] != "v2" || containsMultiline(base)) {
		f.add(manifest, "YouTrack synchronization base must use schema v2 and store hashes for prose")
	}
	return nil
}

func containsMultiline(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.ContainsAny(value, "\r\n")
	case map[string]any:
		for _, item := range value {
			if containsMultiline(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(value, containsMultiline)
	}
	return false
}

func validDate(value any) bool {
	str, ok := value.(string)
	if !ok {
		return false
	}
	_, err := time.Parse(time.DateOnly, str)
	return err == nil
}

func readYAMLFields(tree fs.FS, filename string) (map[string]any, error) {
	data, err := readRegular(tree, filename)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, errors.New("expected a YAML mapping")
	}
	return fields, nil
}

func stringField(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	return value
}

func stringList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := item.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, false
		}
		result = append(result, value)
	}
	return result, true
}

func requirePath(tree fs.FS, filename string, directory bool, f *findings) error {
	info, err := fs.Stat(tree, filename)
	if errors.Is(err, fs.ErrNotExist) {
		f.add(filename, "required path is missing")
		return nil
	}
	if err != nil {
		return err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		f.add(filename, "unexpected file type")
	}
	return nil
}

func checkProjectMembers(tree fs.FS, manifest string, f *findings) (map[string]bool, error) {
	fields, err := readYAMLFields(tree, manifest)
	if err != nil {
		return nil, nil // The file check already reported the manifest.
	}
	usernames, valid := stringList(fields["members"])
	if !valid {
		f.add(manifest, "members must be a list of member usernames")
		return nil, nil
	}
	members := make(map[string]bool, len(usernames))
	for _, username := range usernames {
		if !fs.ValidPath(username) || username == "." || strings.TrimSpace(username) != username ||
			strings.ContainsAny(username, `/\<>:"|?*`) {
			f.add(manifest, fmt.Sprintf("invalid member username %q", username))
			continue
		}
		if members[username] {
			f.add(manifest, fmt.Sprintf("duplicate member username %q", username))
			continue
		}
		members[username] = true
		card := path.Join("members", username)
		for _, file := range []string{"README.md", "AGENTS.md", "vaibe.yaml"} {
			if err := requirePath(tree, path.Join(card, file), false, f); err != nil {
				return nil, err
			}
		}
		filename := path.Join(card, "vaibe.yaml")
		member, err := readYAMLFields(tree, filename)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			f.add(filename, fmt.Sprintf("invalid Member manifest: %v", err))
			continue
		}
		schema, _ := member["schema"].(map[string]any)
		version := schema["version"]
		if schema["kind"] != "Member" || (version != 1 && version != 1.0) || member["username"] != username {
			f.add(filename, "expected a Member/1.0 manifest with a username matching the directory")
		}
	}
	if !members[defaultProjectMember] {
		f.add(manifest, "members must include vaibe-os")
	}
	return members, nil
}
