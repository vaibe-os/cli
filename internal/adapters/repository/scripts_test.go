package repository

import "testing"

func TestMailboxPrivilegesFollowSelectedCoreSource(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"vaibe.yaml": "schema: {kind: Instance}\ncore: github.com/example/base@v1\ndependencies: [github.com/example/core@v1]\n"}
	for name, source := range map[string]string{"alternative": "github.com/example/base@v1", "core": "github.com/example/core@v1"} {
		dir := ".vaibe/packages/" + name + "/"
		files[dir+sourceFile] = source
		files[dir+"vaibe.yaml"] = "schema: {kind: Package}\nname: " + name + "\nprotocol: 1\npackage: {scripts: {directory: ./scripts/}}\n"
		files[dir+"scripts/mailbox/vaibe.yaml"] = "schema: {kind: Script, version: 1.0}\nname: mailbox\nscript: {runtime: starlark, main: main.star, commands: {scan: {summary: Scan}}}\n"
		files[dir+"scripts/mailbox/main.star"] = "def main(command, input):\n    return {}\n"
	}
	writeWorkspaceFiles(t, root, files)
	packages, err := Scripts(root)
	if err != nil {
		t.Fatal(err)
	}
	if !packages["alternative"]["mailbox"].Core || packages["core"]["mailbox"].Core {
		t.Fatal("granted mailbox access by package name")
	}
}
