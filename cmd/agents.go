package cmd

import "github.com/spf13/cobra"

func newAgentsCmd(root *rootOptions) *cobra.Command {
	spec := kindSpecFor(KindAgent)
	cmd := &cobra.Command{
		Use:     "agents",
		Aliases: []string{"agent"},
		Short:   "Manage agents",
	}
	cmd.AddCommand(
		newKindAddCmd(root, spec, "path to agent directory within repo", "local agent name (default: from path)"),
		newKindListCmd(root, spec),
		newKindRemoveCmd(root, spec),
	)
	return cmd
}
