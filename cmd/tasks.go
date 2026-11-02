package cmd

import "github.com/spf13/cobra"

var tasksCmd = &cobra.Command{
	Use:     "tasks",
	Aliases: []string{"task"},
	Short:   "Manage tasks",
}

var (
	taskAddPath string
	taskAddName string
	taskAddRef  string
)

var taskSpec = kindSpecFor(KindTask)
var tasksAddCmd = newKindAddCmd(taskSpec, &taskAddPath, &taskAddName, &taskAddRef)
var tasksListCmd = newKindListCmd(taskSpec)
var tasksRemoveCmd = newKindRemoveCmd(taskSpec)

func init() {
	tasksAddCmd.Flags().StringVar(&taskAddPath, "path", "", "path to task directory within repo")
	tasksAddCmd.Flags().StringVar(&taskAddName, "name", "", "local task name (default: from path)")
	tasksAddCmd.Flags().StringVar(&taskAddRef, "ref", "", "git branch, tag, or commit to track")
	tasksAddCmd.Flags().BoolVar(&addPreview, "preview", false, "show what would install without writing anything")
	tasksAddCmd.Flags().BoolVar(&addPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	tasksRemoveCmd.Flags().BoolVar(&removePreview, "preview", false, "show what would remove without changing anything")
	tasksRemoveCmd.Flags().BoolVar(&removePreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	tasksCmd.AddCommand(tasksAddCmd)
	tasksCmd.AddCommand(tasksListCmd)
	tasksCmd.AddCommand(tasksRemoveCmd)
	rootCmd.AddCommand(tasksCmd)
}
