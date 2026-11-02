package cmd

import "github.com/spf13/cobra"

var agentsCmd = &cobra.Command{
	Use:     "agents",
	Aliases: []string{"agent"},
	Short:   "Manage agents",
}

var (
	agentAddPath string
	agentAddName string
	agentAddRef  string
)

var agentSpec = kindSpecFor(KindAgent)
var agentsAddCmd = newKindAddCmd(agentSpec, &agentAddPath, &agentAddName, &agentAddRef)
var agentsListCmd = newKindListCmd(agentSpec)
var agentsRemoveCmd = newKindRemoveCmd(agentSpec)

func init() {
	agentsAddCmd.Flags().StringVar(&agentAddPath, "path", "", "path to agent directory within repo")
	agentsAddCmd.Flags().StringVar(&agentAddName, "name", "", "local agent name (default: from path)")
	agentsAddCmd.Flags().StringVar(&agentAddRef, "ref", "", "git branch, tag, or commit to track")
	agentsAddCmd.Flags().BoolVar(&addPreview, "preview", false, "show what would install without writing anything")
	agentsAddCmd.Flags().BoolVar(&addPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	agentsRemoveCmd.Flags().BoolVar(&removePreview, "preview", false, "show what would remove without changing anything")
	agentsRemoveCmd.Flags().BoolVar(&removePreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	agentsCmd.AddCommand(agentsAddCmd)
	agentsCmd.AddCommand(agentsListCmd)
	agentsCmd.AddCommand(agentsRemoveCmd)
	rootCmd.AddCommand(agentsCmd)
}
