package cmd

import (
	"io"
	"os"

	"github.com/manuelkienlein/goarchive/internal/app"
	archiveservice "github.com/manuelkienlein/goarchive/internal/archive"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"
	"github.com/manuelkienlein/goarchive/internal/inspection"
	"github.com/manuelkienlein/goarchive/internal/modernize"
	repomanager "github.com/manuelkienlein/goarchive/internal/repository/manager"

	"github.com/spf13/cobra"
)

// Execute starts the command-line application.
func Execute() error {
	return NewRootCmd(os.Stdout, os.Stderr).Execute()
}

// NewRootCmd builds a new command tree. Keeping construction in a function
// makes commands easy to test without sharing global state.
func NewRootCmd(out, errOut io.Writer) *cobra.Command {
	return NewRootCmdWithServices(out, errOut, app.Services{
		Archives:     archiveservice.NewService(),
		Inspector:    inspection.New(),
		Inventory:    inspection.New(),
		Modernizer:   modernize.New(),
		Repositories: repomanager.NewService(),
	})
}

// NewRootCmdWithServices wires use-case implementations into the CLI. The
// default executable provides local and S3 repositories, archives, inspection,
// and conservative modernization through explicit service boundaries.
func NewRootCmdWithServices(out, errOut io.Writer, services app.Services) *cobra.Command {
	var (
		configFile string
		cfg        appconfig.Config
		ui         = &uiOptions{color: "auto"}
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
	flags.String("working-dir", "", "directory for temporary archive data")
	flags.String("repository", "", "archive repository (default: configured default_repository)")
	flags.BoolVar(&ui.noInput, "no-input", false, "disable interactive prompts")
	flags.BoolVar(&ui.noProgress, "no-progress", false, "disable interactive progress output")
	flags.BoolVar(&ui.accessible, "accessible", false, "use accessible line-oriented prompts")
	flags.StringVar(&ui.color, "color", "auto", "color output (auto, always, never)")

	rootCmd.PersistentPreRunE = func(command *cobra.Command, _ []string) error {
		if err := ui.validate(); err != nil {
			return err
		}
		if command.Annotations[skipConfigAnnotation] == "true" {
			return nil
		}

		loaded, err := appconfig.Load(configFile, flags)
		if err != nil {
			return err
		}

		cfg = loaded
		return nil
	}

	rootCmd.AddCommand(
		newArchiveCmd(services.Archives, func() appconfig.Config { return cfg }, ui),
		newConfigCmd(func() appconfig.Config { return cfg }),
		newInspectCmd(services.Inspector, ui),
		newInventoryCmd(services.Inventory, ui),
		newModernizeCmd(services.Modernizer, func() appconfig.Config { return cfg }, ui),
		newRepositoryCmd(services.Repositories, func() appconfig.Config { return cfg }, ui),
		newRestoreCmd(services.Archives, func() appconfig.Config { return cfg }, ui),
		newVersionCmd(),
	)

	return rootCmd
}
