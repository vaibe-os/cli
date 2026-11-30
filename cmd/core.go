package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type coreSource struct {
	dependency string
	location   string
	revision   string
	local      bool
}

func parseCoreSource(dependency, target string) (coreSource, error) {
	if strings.TrimSpace(dependency) == "" {
		return coreSource{}, errors.New("core package source is required")
	}
	source := coreSource{dependency: dependency, location: dependency}
	if at := strings.LastIndexByte(dependency, '@'); at >= 0 && !isGitUserSeparator(dependency, at) {
		source.location, source.revision = dependency[:at], dependency[at+1:]
		if source.location == "" || source.revision == "" {
			return coreSource{}, errors.New("expected a core package source and revision")
		}
	}

	first, _, hasSlash := strings.Cut(source.location, "/")
	switch {
	case strings.Contains(source.location, "://"):
	case strings.Contains(first, ":") && !filepath.IsAbs(source.location):
	case hasSlash && first != "." && first != ".." && strings.Contains(first, ".") && !filepath.IsAbs(source.location):
		source.location = "https://" + source.location
	default:
		source.local = true
		isRelative := !filepath.IsAbs(source.location)
		absolute, err := filepath.Abs(source.location)
		if err != nil {
			return coreSource{}, err
		}
		source.location = absolute
		if isRelative {
			relative, err := filepath.Rel(target, absolute)
			if err != nil {
				return coreSource{}, err
			}
			source.dependency = filepath.ToSlash(relative)
			if source.revision != "" {
				source.dependency += "@" + source.revision
			}
		}
	}
	return source, nil
}

func isGitUserSeparator(source string, at int) bool {
	if scheme := strings.Index(source, "://"); scheme >= 0 {
		host := scheme + 3
		return at >= host && !strings.Contains(source[host:at], "/") && strings.Contains(source[at+1:], "/")
	}
	first, _, _ := strings.Cut(source, "/")
	return at < len(first) && strings.Contains(first[at+1:], ":")
}

func (source coreSource) install(ctx context.Context, destination string) error {
	if source.local && source.revision == "" {
		root, err := filepath.EvalSymlinks(source.location)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, parent)
		if err != nil {
			return err
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return errors.New("instance folder must be outside the local core package")
		}
		return os.CopyFS(destination, packageFS{os.DirFS(root)})
	}

	args := []string{"clone", "--depth", "1", "--no-local"}
	if source.revision != "" {
		args = append(args, "--branch", source.revision)
	}
	args = append(args, "--", source.location, destination)
	output, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
	if err != nil {
		if message := strings.TrimSpace(string(output)); message != "" {
			return fmt.Errorf("git clone: %w\n%s", err, message)
		}
		return fmt.Errorf("git clone: %w", err)
	}
	return os.RemoveAll(filepath.Join(destination, ".git"))
}

type packageFS struct {
	fs.FS
}

func (source packageFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(source.FS, name)
	if err != nil {
		return nil, err
	}
	files := entries[:0]
	for _, entry := range entries {
		if entry.Name() != ".git" {
			files = append(files, entry)
		}
	}
	return files, nil
}
