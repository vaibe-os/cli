package packagesource

type OfficialPackage struct {
	Name       string
	Repository string
}

func OfficialPackages() []OfficialPackage {
	return []OfficialPackage{{Name: "project-manager", Repository: "pkg-projects-management"}}
}

func ResolveOfficialPackage(source string) string {
	for _, pkg := range OfficialPackages() {
		if source == pkg.Name || source == pkg.Repository {
			return "github.com/vaibe-os/" + pkg.Repository
		}
	}
	return source
}
