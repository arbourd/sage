package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// resourceTypes are the resource types sage implements, and the ones the root
// description must name. Its help advertised prompts, rules, and MCP configs
// before kata 7ccb; unimplementedCapabilityTerms below is the denylist that
// keeps those specific claims from returning. Keep both lists current when a
// resource kind is added.
var resourceTypes = []string{"skills", "agents", "tasks", "memories", "commands"}

// unimplementedCapabilityTerms are the resource types sage does not support.
var unimplementedCapabilityTerms = []struct {
	name string
	// pattern matches the term in help text.
	pattern *regexp.Regexp
	// requiresResourceClaim reports whether the term only counts as a capability
	// claim next to a supported resource type. The singular "prompt" is an
	// ordinary English verb ("do not prompt", "this command will prompt"), so it
	// needs that context; the plural "prompts" is only ever a resource type, and
	// "rules" and "mcp" have no legitimate use in help text at all.
	requiresResourceClaim bool
}{
	{"prompts", regexp.MustCompile(`\bprompts\b`), false},
	{"prompt", regexp.MustCompile(`\bprompt\b`), true},
	{"rules", regexp.MustCompile(`\brules?\b`), false},
	{"mcp", regexp.MustCompile(`\bmcp\b`), false},
}

// pathToken matches install-path tokens such as ".agents/" so that a mention of
// a directory is not mistaken for a mention of the "agents" resource type.
var pathToken = regexp.MustCompile(`\.agents[\w./-]*`)

// resourceTerm matches help text that talks about resource types. It is built
// from resourceTypes so the two cannot drift apart. Only the plural forms are
// matched: the singular "command" would also match prose about a CLI command,
// which is not a resource-type claim.
var resourceTerm = regexp.MustCompile(`(?i)\b(?:` + strings.Join(quotedResourceTypes(), "|") + `)\b`)

// quotedResourceTypes returns every supported resource type escaped for use in a
// regular expression alternation.
func quotedResourceTypes() []string {
	quoted := make([]string, 0, len(resourceTypes))
	for _, kind := range resourceTypes {
		quoted = append(quoted, regexp.QuoteMeta(kind))
	}
	return quoted
}

// unimplementedClaims returns the unsupported resource types an individual help
// string advertises. Terms marked requiresResourceClaim only count as claims in
// text that also mentions a supported resource type, so a flag usage reading
// "do not prompt" is not a violation.
func unimplementedClaims(text string) []string {
	var claims []string
	// Install paths are stripped first: ".agents/mcp/" names a directory, not a
	// capability, and "/" is a word boundary.
	scanned := pathToken.ReplaceAllString(text, " ")
	mentionsResources := resourceTerm.MatchString(scanned)
	lower := strings.ToLower(scanned)
	for _, term := range unimplementedCapabilityTerms {
		if term.requiresResourceClaim && !mentionsResources {
			continue
		}
		if term.pattern.MatchString(lower) {
			claims = append(claims, term.name)
		}
	}
	return claims
}

// helpTexts returns every user-facing help string a reader can see: the command's
// Use/Short/Long plus the usage line of every flag it declares.
func helpTexts(c *cobra.Command) []string {
	texts := []string{c.Use, c.Short, c.Long, c.Example}
	c.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		texts = append(texts, f.Usage)
	})
	return texts
}

func TestUnimplementedClaims(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "the capability claim this issue removed",
			text: "sage manages skills, prompts, rules, and MCP configs across AI agents.",
			want: []string{"prompts", "rules", "mcp"},
		},
		{
			name: "unsupported type listed before the supported ones",
			text: "Installs MCP servers, skills, and agents",
			want: []string{"mcp"},
		},
		{
			name: "unsupported type on a line-wrapped sentence with no resource term",
			text: "sage manages skills and agents.\nAlso configures MCP servers and rules.",
			want: []string{"rules", "mcp"},
		},
		{
			name: "the live root description is clean",
			text: NewRootCmd().Long,
			want: nil,
		},
		{
			name: "unsupported type claimed without naming a supported one",
			text: "sage also configures MCP servers",
			want: []string{"mcp"},
		},
		{
			name: "unsupported singular type next to a supported one",
			text: "installs agents and prompt libraries",
			want: []string{"prompt"},
		},
		{
			name: "a bare resource-type claim is caught",
			text: "Manage prompts",
			want: []string{"prompts"},
		},
		{
			name: "text that never talks about resources is not a capability claim",
			text: "Do not prompt for confirmation",
			want: nil,
		},
		{
			name: "an install path is not a capability claim",
			text: "installs skills into .agents/mcp/",
			want: nil,
		},
		{
			name: "an install path is not a resource-type mention",
			text: "path to the .agents directory; do not prompt before overwriting",
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := unimplementedClaims(tt.text)
			slices.Sort(got)
			want := slices.Clone(tt.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("unimplementedClaims(%q) = %v, want %v", tt.text, got, want)
			}
		})
	}
}

// TestHelpTextAdvertisesNoUnimplementedCapability fails if any command's help
// claims a resource type that no command implements.
func TestHelpTextAdvertisesNoUnimplementedCapability(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, text := range helpTexts(c) {
			if claims := unimplementedClaims(text); len(claims) > 0 {
				t.Errorf("%s: help text advertises unimplemented %s — reword it, or record the exception in unimplementedCapabilityTerms: %q",
					c.CommandPath(), strings.Join(claims, ", "), text)
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(NewRootCmd())
}

// TestRootLongDescribesInstalledResourceTypes requires the top-level description
// to name the resource types sage actually installs. Path-like tokens are
// stripped first so that "agents" in ".agents/" cannot satisfy the check.
func TestRootLongDescribesInstalledResourceTypes(t *testing.T) {
	root := NewRootCmd()
	claims := pathToken.ReplaceAllString(root.Long, " ")
	for _, kind := range resourceTypes {
		if !regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(kind) + `\b`).MatchString(claims) {
			t.Errorf("root command Long description does not mention the %s it installs: %q", kind, root.Long)
		}
	}
}

// TestRemovalHintsNameRealCommands fails if a hint sends the user to a command
// the CLI does not implement. Each hint is resolved against the live command
// tree, so renaming a subcommand breaks this test instead of shipping a dead end.
func TestRemovalHintsNameRealCommands(t *testing.T) {
	root := NewRootCmd()
	for _, kind := range allResourceKinds {
		hint := removalHint(kind, "example")
		if kind == KindCommand {
			// Commands have no subcommand, so the hint must not pretend they do.
			if strings.HasPrefix(hint, "sage ") {
				t.Errorf("removal hint for %s promises a command that does not exist: %q", kind, hint)
			}
			// Commands are installed as real files, so the hint has to cover the
			// manifest entry and the installed copy.
			if !strings.Contains(hint, "sage.yaml") || !strings.Contains(hint, "file") {
				t.Errorf("removal hint for %s does not say what to delete instead: %q", kind, hint)
			}
			continue
		}
		parts := strings.Fields(hint) // sage <group> remove <name>
		if len(parts) != 4 || parts[0] != "sage" || parts[2] != "remove" {
			t.Fatalf("unexpected removal hint shape for %s: %q", kind, hint)
		}
		cmd, _, err := root.Find([]string{parts[1], parts[2]})
		if err != nil || cmd == nil || cmd == root {
			t.Errorf("removal hint for %s names a command that does not exist: %q", kind, hint)
		}
	}
}

// TestExistingDestinationErrorCarriesAWorkingHint exercises the error a user
// actually sees when a destination is occupied, for a kind whose remove command
// exists and for the one that has none.
func TestExistingDestinationErrorCarriesAWorkingHint(t *testing.T) {
	dir := t.TempDir()
	src := t.TempDir()
	dst := filepath.Join(dir, "my-skill")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}

	err := linkPath(src, dst, KindSkill)
	if err == nil {
		t.Fatal("expected an error when the destination is a real directory")
	}
	if got := err.Error(); !strings.Contains(got, "sage skills remove my-skill") {
		t.Errorf("error does not name the real remove command: %q", got)
	} else if strings.Contains(got, "sage remove ") {
		t.Errorf("error still points at a command that does not exist: %q", got)
	}

	cmdErr := linkPath(src, dst, KindCommand)
	if cmdErr == nil {
		t.Fatal("expected an error when the destination is a real directory")
	}
	if got := cmdErr.Error(); !strings.Contains(got, "sage.yaml") {
		t.Errorf("command hint does not say what to edit instead: %q", got)
	}
}
