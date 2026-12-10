package commands

import (
	"fmt"
	"maps"
	"omnillm/internal/database"
	"os"
	"slices"

	"github.com/spf13/cobra"
)

var MigrateDatabaseCmd = &cobra.Command{
	Use:   "migrate-database <sqlite-snapshot>",
	Short: "Import a SQLite snapshot into an empty OMNILLM_DATABASE_URL database",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		counts, err := database.ImportSQLiteToPostgres(cmd.Context(), args[0], os.Getenv(database.PostgresURLEnv))
		if err != nil {
			return err
		}
		for _, table := range slices.Sorted(maps.Keys(counts)) {
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %d rows verified\n", table, counts[table])
		}
		return nil
	},
}
