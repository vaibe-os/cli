package hosting

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type CLI struct{}

func (CLI) Run(ctx context.Context, dir, tool string, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, tool, args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GH_REPO", "GITLAB_REPO":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s failed. Check installation, login and repository permissions: %w", tool, err)
	}
	return strings.TrimSpace(string(out)), nil
}
