package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	// These values can be replaced at build time with -ldflags.
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

const skipConfigAnnotation = "goarchive.dev/skip-config"

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "version",
		Short:       "Print version information",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{skipConfigAnnotation: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"goarchive %s (commit: %s, built: %s)\n",
				Version,
				Commit,
				Date,
			)
			return err
		},
	}
}
