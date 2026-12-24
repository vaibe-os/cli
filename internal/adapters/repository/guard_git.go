package repository

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"vaibe-os/cli/internal/entity"
)

func checkGitState(ctx context.Context, workspace *os.Root, guard entity.Guard) ([]entity.GuardFinding, error) {
	root := workspace.Name()
	tree := workspace.FS()
	f := findings{guard: guard}
	repository, err := gitWorkspace(root)
	if err != nil {
		return nil, err
	}
	if !repository {
		if guard.Check == "repository-layout" {
			return nil, errors.New("repository-layout requires an instance inside a Git worktree")
		}
		return nil, entity.GuardSkipped("No Git worktree. Run git init here for local checks. No remote required.")
	}
	switch guard.Check {
	case "knowledge-deletions":
		if _, err := runGuardGit(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				return nil, entity.GuardSkipped("No HEAD yet. Make a local commit to compare tracked knowledge. No push required.")
			}
			return nil, err
		}
		data, err := runGuardGit(ctx, root, "diff", "--relative", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-only", "--diff-filter=D", "-z", "HEAD", "--", ".")
		if err != nil {
			return nil, err
		}
		for file := range strings.SplitSeq(string(data), "\x00") {
			if knowledgePath(file) {
				f.add(file, "tracked knowledge was removed since HEAD; review its replacement or migration before accepting the change")
			}
		}
	case "portable-paths":
		data, err := runGuardGit(ctx, root, "ls-files", "--cached", "-z", "--", ".")
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, entity.GuardSkipped("No indexed files here. Stage the files to check with git add -- <paths>. Untracked paths are excluded.")
		}
		checkPortableNames(string(data), &f)
	case "repository-layout":
		if err := checkRepositoryLayout(ctx, tree, root, &f); err != nil {
			return f.items, err
		}
	}
	return f.items, nil
}

func gitWorkspace(start string) (bool, error) {
	for dir := start; ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		if filepath.Dir(dir) == dir {
			return false, nil
		}
	}
}

func runGuardGit(ctx context.Context, root string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w. Check the current worktree with git status and inspect the nearest .git marker", args[0], err)
	}
	return output, nil
}

func knowledgePath(file string) bool {
	return strings.HasPrefix(file, "knowledge-base/") ||
		(strings.HasPrefix(file, "projects/") && strings.Contains(file, "/knowledge-base/")) ||
		strings.HasPrefix(file, ".vaibe/instance/skills/") || strings.HasPrefix(file, ".vaibe/instance/rules/")
}

var windowsDevice = regexp.MustCompile(`^(?:con|prn|aux|nul|conin\$|conout\$|com[1-9¹²³]|lpt[1-9¹²³])$`)

func checkPortableNames(files string, f *findings) {
	seen := make(map[string]string)
	checked := make(map[string]bool)
	for filename := range strings.SplitSeq(files, "\x00") {
		if filename == "" {
			continue
		}
		var prefix string
		for component := range strings.SplitSeq(filename, "/") {
			prefix = path.Join(prefix, component)
			if checked[prefix] {
				continue
			}
			checked[prefix] = true
			base, _, _ := strings.Cut(component, ".")
			if strings.ContainsAny(component, `<>:"\|?*`) || strings.ContainsFunc(component, func(r rune) bool { return r < 32 }) ||
				strings.TrimRight(component, ". ") != component || windowsDevice.MatchString(strings.ToLower(strings.TrimRight(base, " "))) {
				f.add(prefix, "tracked path component cannot be represented on Windows")
			}
			key := strings.ToLower(strings.TrimRight(prefix, ". "))
			if previous := seen[key]; previous != "" && previous != prefix {
				f.add(prefix, "tracked path collides on case-insensitive filesystems with "+previous)
			} else {
				seen[key] = prefix
			}
		}
	}
}

func checkRepositoryLayout(ctx context.Context, tree fs.FS, root string, f *findings) error {
	index, err := runGuardGit(ctx, root, "ls-files", "--stage", "-z", "--", "repositories")
	if err != nil {
		return err
	}
	var declarations []string
	if _, err := readRegular(tree, ".gitmodules"); err == nil {
		data, err := runGuardGit(ctx, root, "config", "--no-includes", "--file", ".gitmodules", "--null", "--get-regexp", `^submodule\..*\.path$`)
		var exit *exec.ExitError
		if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
			return err
		}
		for record := range strings.SplitSeq(string(data), "\x00") {
			_, file, found := strings.Cut(record, "\n")
			if found {
				declarations = append(declarations, file)
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	groups := map[string]bool{"repositories": true}
	submodules := make(map[string]bool)
	for record := range strings.SplitSeq(string(index), "\x00") {
		header, file, found := strings.Cut(record, "\t")
		if !found || !strings.HasPrefix(file, "repositories/") || !strings.HasPrefix(header, "160000 ") {
			continue
		}
		submodules[file] = true
		if !slices.Contains(declarations, file) {
			f.add(file, "Git submodule has no matching path in .gitmodules")
		}
		for dir := path.Dir(file); dir != "repositories"; dir = path.Dir(dir) {
			groups[dir] = true
		}
	}
	for _, file := range declarations {
		if strings.HasPrefix(file, "repositories/") && !submodules[file] {
			f.add(file, ".gitmodules path has no matching Git submodule entry")
		}
	}
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		entries, err := optionalEntries(tree, group)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			file := path.Join(group, entry.Name())
			if !entry.IsDir() || (!submodules[file] && !groups[file]) {
				f.add(file, "repositories/ may contain only registered submodules and their group directories")
			}
		}
	}
	return nil
}
