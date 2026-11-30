package entity

type Harness struct {
	Enabled  bool
	UseRules bool
	UseFull  bool
}

type Resource struct {
	Kind              string
	Name              string
	Summary           string
	Source            string
	OverriddenSources []string
	Files             map[string][]byte
	Main              string
}
