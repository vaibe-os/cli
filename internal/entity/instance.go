package entity

type Instance struct {
	Name         string
	Dependencies []string
}

type PackageSource struct {
	Dependency string
	Location   string
	Revision   string
	Local      bool
}
