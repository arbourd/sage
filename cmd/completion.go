package cmd

import (
	"strings"

	"github.com/spf13/cobra"
)

// completeResourceNames returns every tracked resource name for shell
// completion of positional selectors.
func completeResourceNames(root *rootOptions) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		cfg, err := LoadConfig(root.agentsDir)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var out []string
		lower := strings.ToLower(toComplete)
		for _, r := range trackedResources(cfg) {
			if toComplete == "" || strings.Contains(strings.ToLower(r.Name), lower) {
				out = append(out, r.Name)
			}
			if r.Repo != "" {
				clean := redactURL(r.Repo)
				if toComplete == "" || strings.Contains(strings.ToLower(clean), lower) {
					out = append(out, clean)
				}
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// completeRemoveNames returns tracked names of the specific kind for
// `sage <kind> remove <name>` completion.
func completeRemoveNames(root *rootOptions, kind ResourceKind) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		cfg, err := LoadConfig(root.agentsDir)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		pool := cfg.Resources(kind)
		lower := strings.ToLower(toComplete)
		var out []string
		for _, r := range pool {
			if toComplete == "" || strings.Contains(strings.ToLower(r.Name), lower) {
				out = append(out, r.Name)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}
