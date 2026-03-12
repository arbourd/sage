package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Sync all resources from the manifest",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if len(cfg.Skills) == 0 {
			fmt.Println("No skills in manifest. Use 'sage skills add' to add one.")
			return nil
		}

		var failed int
		for _, s := range cfg.Skills {
			fmt.Printf("Syncing skill %q from %s ...\n", s.Name, s.Repo)
			if err := syncSkill(agentsDir, s); err != nil {
				fmt.Printf("  ✗ %s\n", err)
				failed++
				continue
			}
			fmt.Printf("  ✓ %s\n", s.Name)
		}

		if failed > 0 {
			return fmt.Errorf("%d skill(s) failed to sync", failed)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(syncCmd)
}
