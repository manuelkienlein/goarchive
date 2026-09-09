package cmd

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	internalprogress "github.com/manuelkienlein/goarchive/internal/progress"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"
)

func runArchiveCreateWizard(
	command *cobra.Command,
	cfg appconfig.Config,
	ui *uiOptions,
	name *string,
) (app.ArchiveRepository, []string, error) {
	repositoryName, err := chooseRepository(command, cfg, ui, "Archive repository")
	if err != nil {
		return app.ArchiveRepository{}, nil, err
	}
	target, err := archiveRepositoryNamed(cfg, repositoryName)
	if err != nil {
		return app.ArchiveRepository{}, nil, err
	}

	workingDirectory, err := os.Getwd()
	if err != nil {
		return app.ArchiveRepository{}, nil, fmt.Errorf("resolve current directory: %w", err)
	}
	primarySource := ""
	additionalSources := ""
	confirmed := true
	form := huh.NewForm(
		newPromptStep("Create archive",
			huh.NewFilePicker().
				Title("Primary source").
				Description("Select a file or directory to archive.").
				CurrentDirectory(workingDirectory).
				DirAllowed(true).
				FileAllowed(true).
				ShowSize(true).
				Picking(true).
				Value(&primarySource).
				Validate(validateExistingSource),
		),
		newPromptStep("Create archive",
			huh.NewText().
				Title("Additional sources (optional)").
				Description("Enter one path per line.").
				Placeholder("./photos\n./documents").
				Lines(4).
				Value(&additionalSources).
				Validate(validateAdditionalSources),
		),
		newPromptStep("Create archive",
			huh.NewInput().
				Title("Archive name (optional)").
				Value(name),
		),
		newPromptStep("Confirm",
			huh.NewConfirm().
				Title("Create this archive?").
				DescriptionFunc(func() string {
					paths := append([]string{primarySource}, splitSourcePaths(additionalSources)...)
					return formatSummary(
						summaryItem("Repository", target.Name),
						summaryItem("Name", fallback(strings.TrimSpace(*name), "—")),
						summaryItem("Sources", strings.Join(paths, "\n")),
					)
				}, []any{&primarySource, &additionalSources, name}).
				Affirmative("Create archive").
				Negative("Cancel").
				Value(&confirmed),
		),
	)
	if err := runHuhForm(command, ui, form); err != nil {
		return app.ArchiveRepository{}, nil, fmt.Errorf("archive setup: %w", err)
	}
	if !confirmed {
		return app.ArchiveRepository{}, nil, errors.New("archive creation canceled")
	}
	paths := append([]string{strings.TrimSpace(primarySource)}, splitSourcePaths(additionalSources)...)
	return target, paths, nil
}

func chooseArchive(
	command *cobra.Command,
	service app.ArchiveService,
	cfg appconfig.Config,
	ui *uiOptions,
	title string,
) (app.ArchiveRepository, string, error) {
	repositoryName, err := chooseRepository(command, cfg, ui, "Archive repository")
	if err != nil {
		return app.ArchiveRepository{}, "", err
	}
	target, err := archiveRepositoryNamed(cfg, repositoryName)
	if err != nil {
		return app.ArchiveRepository{}, "", err
	}

	progressRun := startProgress(command, ui)
	tracker := internalprogress.NewTracker(progressRun.Reporter(), internalprogress.PhaseList, target.Name, 0)
	archives, err := service.List(progressRun.Context(), target)
	if err == nil {
		tracker.Set(int64(len(archives)))
		tracker.Done()
	}
	progressRun.Stop()
	if err != nil {
		return app.ArchiveRepository{}, "", fmt.Errorf("list archives: %w", err)
	}
	if len(archives) == 0 {
		return app.ArchiveRepository{}, "", fmt.Errorf("repository %q contains no archives", target.Name)
	}
	sort.Slice(archives, func(i, j int) bool { return archives[i].CreatedAt.After(archives[j].CreatedAt) })

	archiveID := archives[0].ArchiveID
	options := make([]huh.Option[string], 0, len(archives))
	for _, archive := range archives {
		options = append(options, huh.NewOption(archiveOptionLabel(archive), archive.ArchiveID))
	}
	form := huh.NewForm(newPromptStep(target.Name,
		huh.NewSelect[string]().
			Title(title).
			Description("Type / to filter the archive list.").
			Options(options...).
			Filtering(true).
			Height(12).
			Value(&archiveID),
	))
	if err := runHuhForm(command, ui, form); err != nil {
		return app.ArchiveRepository{}, "", fmt.Errorf("select archive: %w", err)
	}
	return target, archiveID, nil
}

func chooseRepository(command *cobra.Command, cfg appconfig.Config, ui *uiOptions, title string) (string, error) {
	if len(cfg.Repositories) == 0 {
		return "", errors.New("no repositories configured; run repository add first")
	}
	if cfg.SelectedRepository != "" {
		if _, _, err := cfg.ResolveRepository(cfg.SelectedRepository); err != nil {
			return "", err
		}
		return cfg.SelectedRepository, nil
	}

	names := make([]string, 0, len(cfg.Repositories))
	for name := range cfg.Repositories {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 1 {
		return names[0], nil
	}
	selected := cfg.DefaultRepository
	if selected == "" {
		selected = names[0]
	}
	options := make([]huh.Option[string], 0, len(names))
	for _, name := range names {
		configured := cfg.Repositories[name]
		label := fmt.Sprintf("%s  (%s: %s)", name, configured.Backend, repositoryDestination(configured))
		options = append(options, huh.NewOption(label, name))
	}
	form := huh.NewForm(newPromptStep("Repository",
		huh.NewSelect[string]().
			Title(title).
			Options(options...).
			Value(&selected),
	))
	if err := runHuhForm(command, ui, form); err != nil {
		return "", fmt.Errorf("select repository: %w", err)
	}
	return selected, nil
}

func confirmArchiveDeletion(command *cobra.Command, ui *uiOptions, repositoryName, archiveID string) error {
	confirmed := false
	form := huh.NewForm(newPromptStep("Permanent deletion",
		huh.NewConfirm().
			Title("Delete this archive permanently?").
			Description(formatSummary(
				summaryItem("Repository", repositoryName),
				summaryItem("Archive", archiveID),
			)+"\n\nThis action cannot be undone.").
			Affirmative("Delete archive").
			Negative("Cancel").
			Value(&confirmed),
	))
	if err := runHuhForm(command, ui, form); err != nil {
		return fmt.Errorf("confirm archive deletion: %w", err)
	}
	if !confirmed {
		return errors.New("archive deletion canceled")
	}
	return nil
}

func runRestoreOptionsWizard(
	command *cobra.Command,
	ui *uiOptions,
	repositoryName, archiveID string,
	targetDir *string,
	verify, overwrite *bool,
) error {
	confirmed := true
	form := huh.NewForm(
		newPromptStep("Restore archive",
			huh.NewInput().
				Title("Restore destination").
				Description("The directory is created when it does not exist.").
				Value(targetDir).
				Validate(func(value string) error {
					if strings.TrimSpace(value) == "" {
						return errors.New("restore destination must not be empty")
					}
					return nil
				}),
		),
		newPromptStep("Restore archive",
			huh.NewConfirm().
				Title("Verify the complete archive before restoring?").
				Value(verify),
		),
		newPromptStep("Restore archive",
			huh.NewConfirm().
				Title("Overwrite existing files?").
				Description("Disabled is the safer default.").
				Value(overwrite),
		),
		newPromptStep("Confirm",
			huh.NewConfirm().
				Title("Restore this archive?").
				DescriptionFunc(func() string {
					return formatSummary(
						summaryItem("Repository", repositoryName),
						summaryItem("Archive", archiveID),
						summaryItem("Destination", *targetDir),
						summaryItem("Verify first", yesNo(*verify)),
						summaryItem("Overwrite", yesNo(*overwrite)),
					)
				}, []any{targetDir, verify, overwrite}).
				Affirmative("Restore archive").
				Negative("Cancel").
				Value(&confirmed),
		),
	)
	if err := runHuhForm(command, ui, form); err != nil {
		return fmt.Errorf("restore setup: %w", err)
	}
	if !confirmed {
		return errors.New("restore canceled")
	}
	return nil
}

func archiveRepositoryNamed(cfg appconfig.Config, name string) (app.ArchiveRepository, error) {
	cfg.SelectedRepository = name
	return archiveRepository(cfg)
}

func archiveOptionLabel(archive manifest.Manifest) string {
	return fmt.Sprintf(
		"%s  %s  %s  %s",
		archive.ArchiveID,
		fallback(archive.Name, "(unnamed)"),
		archive.CreatedAt.Local().Format("2006-01-02 15:04"),
		humanBytes(archive.Statistics.Bytes),
	)
}

func validateExistingSource(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("select a source path")
	}
	if _, err := os.Lstat(value); err != nil {
		return fmt.Errorf("source %q: %w", value, err)
	}
	return nil
}

func validateAdditionalSources(value string) error {
	for _, source := range splitSourcePaths(value) {
		if err := validateExistingSource(source); err != nil {
			return err
		}
	}
	return nil
}

func splitSourcePaths(value string) []string {
	var paths []string
	for _, line := range strings.Split(value, "\n") {
		if path := strings.TrimSpace(line); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

func fallback(value, replacement string) string {
	if strings.TrimSpace(value) == "" {
		return replacement
	}
	return value
}
