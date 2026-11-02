package cmd

import "github.com/spf13/cobra"

var memoriesCmd = &cobra.Command{
	Use:     "memories",
	Aliases: []string{"memory"},
	Short:   "Manage memories",
}

var (
	memoryAddPath string
	memoryAddName string
	memoryAddRef  string
)

var memorySpec = kindSpecFor(KindMemory)
var memoriesAddCmd = newKindAddCmd(memorySpec, &memoryAddPath, &memoryAddName, &memoryAddRef)
var memoriesListCmd = newKindListCmd(memorySpec)
var memoriesRemoveCmd = newKindRemoveCmd(memorySpec)

func init() {
	memoriesAddCmd.Flags().StringVar(&memoryAddPath, "path", "", "path to memory file within repo")
	memoriesAddCmd.Flags().StringVar(&memoryAddName, "name", "", "local memory name (default: from filename)")
	memoriesAddCmd.Flags().StringVar(&memoryAddRef, "ref", "", "git branch, tag, or commit to track")
	memoriesAddCmd.Flags().BoolVar(&addPreview, "preview", false, "show what would install without writing anything")
	memoriesAddCmd.Flags().BoolVar(&addPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	memoriesRemoveCmd.Flags().BoolVar(&removePreview, "preview", false, "show what would remove without changing anything")
	memoriesRemoveCmd.Flags().BoolVar(&removePreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	memoriesCmd.AddCommand(memoriesAddCmd)
	memoriesCmd.AddCommand(memoriesListCmd)
	memoriesCmd.AddCommand(memoriesRemoveCmd)
	rootCmd.AddCommand(memoriesCmd)
}
