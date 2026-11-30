package entity

type Harness struct {
	Enabled  bool
	UseRules bool
	UseFull  bool
}

type RuleLayer int

const (
	CoreRuleLayer RuleLayer = iota
	PackageRuleLayer
	InstanceRuleLayer
)

type HarnessFile struct {
	Content    []byte
	Executable bool
}

type Resource struct {
	Kind              string
	Name              string
	Summary           string
	Source            string
	OverriddenSources []string
	Files             map[string][]byte
	ExecutableFiles   map[string]bool
	Main              string
	RuleLayer         RuleLayer
	RuleOrder         int
}
