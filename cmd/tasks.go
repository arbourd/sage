package cmd

import "github.com/spf13/cobra"

func newTasksCmd(root *rootOptions) *cobra.Command {
	spec := kindSpecFor(KindTask)
	cmd := &cobra.Command{
		Use:     "tasks",
		Aliases: []string{"task"},
		Short:   "Manage tasks",
	}
	cmd.AddCommand(
		newKindAddCmd(root, spec, "path to task directory within repo", "local task name (default: from path)"),
		newKindListCmd(root, spec),
		newKindRemoveCmd(root, spec),
	)
	return cmd
}
