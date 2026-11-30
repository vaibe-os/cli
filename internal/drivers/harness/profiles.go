package harness

import "vaibe-os/cli/internal/usecase/harness"

type profile struct {
	directory     string
	context       string
	ruleExtension string
	skills        string
	settings      string
	serverKey     string
	registerRules bool
	commandSkill  bool
}

var profiles = map[string]profile{
	"claude": {
		directory: ".claude", context: "CLAUDE.md", ruleExtension: ".md",
		skills: ".claude/skills", settings: ".mcp.json", serverKey: "mcpServers",
	},
	"codex": {
		directory: ".codex", context: "AGENTS.md", skills: ".agents/skills",
		settings: ".codex/config.toml", serverKey: "mcp_servers", commandSkill: true,
	},
	"cursor": {
		directory: ".cursor", context: "AGENTS.md", ruleExtension: ".mdc",
		skills: ".cursor/skills", settings: ".cursor/mcp.json", serverKey: "mcpServers",
	},
	"kilo": {
		directory: ".kilo", context: "AGENTS.md", ruleExtension: ".md",
		skills: ".kilo/skills", settings: ".kilo/kilo.json", serverKey: "mcp", registerRules: true,
	},
	"kimi": {
		directory: ".kimi-code", context: ".kimi-code/AGENTS.md", skills: ".kimi-code/skills",
		settings: ".kimi-code/mcp.json", serverKey: "mcpServers", commandSkill: true,
	},
	"kodik": {
		directory: ".kodik", context: "AGENTS.md", ruleExtension: ".md",
		skills: ".kodik/skills", settings: harness.VariantDirectory + "/kodik/mcp.json",
		serverKey: "servers", commandSkill: true,
	},
	"opencode": {
		directory: ".opencode", context: "AGENTS.md", ruleExtension: ".md",
		skills: ".opencode/skills", settings: ".opencode/opencode.json", serverKey: "mcp", registerRules: true,
	},
	"qwen": {
		directory: ".qwen", context: "QWEN.md", ruleExtension: ".md",
		skills: ".qwen/skills", settings: ".qwen/settings.json", serverKey: "mcpServers",
	},
}
