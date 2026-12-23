package packagesource

import "testing"

func TestOfficialNames(t *testing.T) {
	for _, name := range []string{"project-management", "gitlab", "youtrack"} {
		for _, ref := range []string{"", "@v1.2.3"} {
			if got := ResolveOfficialPackage(name + ref); got != "github.com/vaibe-os/"+name+ref {
				t.Errorf("wrong source for %s: %s", name, got)
			}
		}
	}
	for _, src := range []string{"custom", "github.com/another/gitlab@main", "./youtrack"} {
		if ResolveOfficialPackage(src) != src {
			t.Errorf("rewrote external source %s", src)
		}
	}
}
