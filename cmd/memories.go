package cmd

import "github.com/spf13/cobra"

func newMemoriesCmd(root *rootOptions) *cobra.Command {
	spec := kindSpecFor(KindMemory)
	cmd := &cobra.Command{
		Use:     "memories",
		Aliases: []string{"memory"},
		Short:   "Manage memories",
	}
	cmd.AddCommand(
		newKindAddCmd(root, spec, "path to memory file within repo", "local memory name (default: from filename)"),
		newKindListCmd(root, spec),
		newKindRemoveCmd(root, spec),
	)
	return cmd
}
