package entity

type Guard struct {
	ID           string
	ManifestPath string
	Check        string
	Severity     string
	ResourceKind string
	Roots        []string
	Workspace    bool
}

type GuardFinding struct {
	Guard    string `json:"guard"`
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Message  string `json:"message"`
}

type GuardError struct {
	Guard   string `json:"guard,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}
