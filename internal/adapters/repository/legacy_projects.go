package repository

func legacyProtectedRules() []string {
	return []string{"ontology", "manifesto", "guards", "interactive-patterns"}
}

func checkLegacyStatus(fields map[string]any, archived bool, filename string, f *findings) {
	if (fields["status"] == "архивировано") != archived {
		f.add(filename, "archived status must agree with the 000-archive directory")
	}
	if fields["status"] == "выполнена" && (fields["completed"] == nil || fields["result_version"] == nil) {
		f.add(filename, "a delivered task requires completed and result_version")
	}
}
