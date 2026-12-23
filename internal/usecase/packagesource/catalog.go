package packagesource

import "strings"

type OfficialPackage struct {
	Name string
}

func OfficialPackages() []OfficialPackage {
	return []OfficialPackage{{Name: "project-management"}, {Name: "gitlab"}, {Name: "youtrack"}}
}

func ResolveOfficialPackage(source string) string {
	name, revision, hasRevision := strings.Cut(source, "@")
	for _, pkg := range OfficialPackages() {
		if name == pkg.Name {
			resolved := "github.com/vaibe-os/" + pkg.Name
			if hasRevision {
				resolved += "@" + revision
			}
			return resolved
		}
	}
	return source
}
