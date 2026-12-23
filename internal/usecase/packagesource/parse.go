package packagesource

import (
	"errors"
	"path/filepath"
	"strings"

	"vaibe-os/cli/internal/entity"
)

func Parse(dependency, base, target string) (entity.PackageSource, error) {
	if strings.TrimSpace(dependency) == "" {
		return entity.PackageSource{}, errors.New("package source is required")
	}
	source := entity.PackageSource{Dependency: dependency, Location: dependency}
	if at := strings.LastIndexByte(dependency, '@'); at >= 0 && !isGitUserSeparator(dependency, at) {
		source.Location, source.Revision = dependency[:at], dependency[at+1:]
		if source.Location == "" || source.Revision == "" {
			return entity.PackageSource{}, errors.New("expected a package source and revision")
		}
	}

	first, _, hasSlash := strings.Cut(source.Location, "/")
	switch {
	case strings.Contains(source.Location, "://"):
	case strings.Contains(first, ":") && !filepath.IsAbs(source.Location):
	case hasSlash && first != "." && first != ".." && strings.Contains(first, ".") && !filepath.IsAbs(source.Location):
		source.Location = "https://" + source.Location
	default:
		source.Local = true
		isRelative := !filepath.IsAbs(source.Location)
		absolute := source.Location
		if isRelative {
			absolute = filepath.Join(base, absolute)
		}
		source.Location = absolute
		if isRelative {
			relative, err := filepath.Rel(target, absolute)
			if err != nil {
				return entity.PackageSource{}, err
			}
			source.Dependency = filepath.ToSlash(relative)
			if source.Dependency != "." && source.Dependency != ".." && !strings.HasPrefix(source.Dependency, "../") {
				source.Dependency = "./" + source.Dependency
			}
			if source.Revision != "" {
				source.Dependency += "@" + source.Revision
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
