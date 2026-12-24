package entity

type GuardSkipped string

func (s GuardSkipped) Error() string { return string(s) }

type Guard struct {
	Script       string
	ID           string
	ManifestPath string
	Check        string
	Severity     string
	ResourceKind string
	Roots        []string
	Workspace    bool
}

type GuardFinding struct {
	Guard          string `json:"guard"`
	Severity       string `json:"severity"`
	Path           string `json:"path"`
	Message        string `json:"message"`
	Recommendation string `json:"recommendation,omitempty"`
}

type GuardError struct {
	Recommendation string `json:"recommendation,omitempty"`
	Guard          string `json:"guard,omitempty"`
	Path           string `json:"path,omitempty"`
	Message        string `json:"message"`
}
