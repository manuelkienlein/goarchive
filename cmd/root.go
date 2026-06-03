package cmd

import (
	"io"
	"os"

	appconfig "GoArchive/internal/config"

	"github.com/spf13/cobra"
)

// Execute starts the command-line application.
func Execute() error {
	return NewRootCmd(os.Stdout, os.Stderr).Execute()
}

// NewRootCmd builds a new command tree. Keeping construction in a function
// makes commands easy to test without sharing global state.
func NewRootCmd(out, errOut io.Writer) *cobra.Command {
	var (
		configFile string
		cfg        appconfig.Config
	)

	rootCmd := &cobra.Command{
		Use:           "goarchive",
		Short:         "Archive files from the command line",
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	rootCmd.SetOut(out)
	rootCmd.SetErr(errOut)

	flags := rootCmd.PersistentFlags()
	flags.StringVar(&configFile, "config", "", "config file (default: .goarchive.yaml)")
	flags.String("log-level", "", "log level (debug, info, warn, error)")
	flags.String("output-dir", "", "directory for generated archives")

	rootCmd.PersistentPreRunE = func(_ *cobra.Command, _ []string) error {
		loaded, err := appconfig.Load(configFile, flags)
		if err != nil {
			return err
		}

		cfg = loaded
		return nil
	}

	rootCmd.AddCommand(
		newConfigCmd(func() appconfig.Config { return cfg }),
		newVersionCmd(),
	)

	return rootCmd
}
