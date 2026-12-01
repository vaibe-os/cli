package harness

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/harness"
)

var markdownDestination = regexp.MustCompile(`\]\((<[^>\r\n]+>|[^\s()<>]+)`)

func (profile profile) usesNativeRules(config entity.Harness) bool {
	return config.UseRules && profile.ruleExtension != ""
}

func nativeRulePath(profile profile, config entity.Harness, resource entity.Resource) string {
	if !profile.usesNativeRules(config) {
		return ""
	}
	filename := fmt.Sprintf("%d-%03d-%s%s", resource.RuleLayer, resource.RuleOrder, resource.Name, profile.ruleExtension)
	return path.Join(profile.directory, "rules", filename)
}

func ruleLinkTargets(name string, profile profile, config entity.Harness, resources []entity.Resource) map[string]string {
	targets := make(map[string]string)
	for _, resource := range resources {
		if resource.Kind != "rule" {
			continue
		}
		target := nativeRulePath(profile, config, resource)
		if !config.UseFull || target == "" {
			target = path.Join(harness.VariantDirectory, name, "rules", resource.Name+".md")
		}
		targets[resource.Source] = target
		for _, source := range resource.OverriddenSources {
			targets[source] = target
		}
	}
	return targets
}

func rewriteRuleLinks(body []byte, source, output string, targets map[string]string) []byte {
	return markdownDestination.ReplaceAllFunc(body, func(match []byte) []byte {
		value := string(match[2:])
		angled := strings.HasPrefix(value, "<")
		if angled {
			value = value[1 : len(value)-1]
		}
		destination, fragment, hasFragment := strings.Cut(value, "#")
		decoded, err := url.PathUnescape(destination)
		if err != nil {
			return match
		}
		candidate := path.Clean(strings.TrimPrefix(decoded, "/"))
		target := targets[candidate]
		if target == "" && !strings.HasPrefix(decoded, "/") {
			target = targets[path.Join(path.Dir(source), decoded)]
		}
		if target == "" {
			return match
		}
		relative, err := filepath.Rel(filepath.FromSlash(path.Dir(output)), filepath.FromSlash(target))
		if err != nil {
			return match
		}
		value = filepath.ToSlash(relative)
		if hasFragment {
			value += "#" + fragment
		}
		if angled {
			value = "<" + value + ">"
		}
		return []byte("](" + value)
	})
}
