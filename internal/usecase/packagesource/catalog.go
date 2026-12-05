package packagesource

import "strings"

type OfficialPackage struct {
	Name       string
	Repository string
}

func OfficialPackages() []OfficialPackage {
	return []OfficialPackage{{Name: "project-manager", Repository: "pkg-projects-management"}}
}

func ResolveOfficialPackage(source string) string {
	name, revision, hasRevision := strings.Cut(source, "@")
	for _, pkg := range OfficialPackages() {
		if name == pkg.Name || name == pkg.Repository {
			resolved := "github.com/vaibe-os/" + pkg.Repository
			if hasRevision {
				resolved += "@" + revision
			}
			return resolved
		}
	}
	return source
}
