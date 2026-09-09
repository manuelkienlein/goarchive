package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/manuelkienlein/goarchive/internal/progress"

	progressbar "charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type uiOptions struct {
	noInput    bool
	noProgress bool
	accessible bool
	color      string
}

type summaryEntry struct {
	label string
	value string
}

func (options *uiOptions) validate() error {
	switch options.color {
	case "auto", "always", "never":
		return nil
	default:
		return fmt.Errorf("invalid --color value %q (use auto, always, or never)", options.color)
	}
}

func (options *uiOptions) canPrompt(command *cobra.Command) bool {
	if options == nil || options.noInput {
		return false
	}
	if options.accessible {
		return true
	}
	return isTerminal(command.InOrStdin()) && isTerminal(command.ErrOrStderr())
}

func (options *uiOptions) colorEnabled(writer io.Writer) bool {
	if options == nil || options.color == "never" {
		return false
	}
	if options.color == "always" {
		return true
	}
	return os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && isTerminal(writer)
}

func isTerminal(value any) bool {
	file, ok := value.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

// newPromptStep keeps interactive forms focused by rendering exactly one
// input control per page. Besides making long wizards easier to scan, using a
// single constructor makes it harder to accidentally reintroduce stacked
// prompts when adding another option later.
func newPromptStep(title string, field huh.Field) *huh.Group {
	group := huh.NewGroup(field)
	if title != "" {
		group.Title(title)
	}
	return group
}

func spacedPromptTheme(base huh.Theme) huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		styles := base.Theme(isDark)
		styles.Group.Title = styles.Group.Title.MarginBottom(1)
		return styles
	})
}

func summaryItem(label string, value any) summaryEntry {
	return summaryEntry{label: label, value: fmt.Sprint(value)}
}

func formatSummary(entries ...summaryEntry) string {
	labelWidth := 0
	for _, entry := range entries {
		labelWidth = max(labelWidth, len(entry.label)+1)
	}

	var result strings.Builder
	for entryIndex, entry := range entries {
		if entryIndex > 0 {
			result.WriteByte('\n')
		}
		lines := strings.Split(entry.value, "\n")
		fmt.Fprintf(&result, "%-*s  %s", labelWidth, entry.label+":", lines[0])
		for _, line := range lines[1:] {
			fmt.Fprintf(&result, "\n%-*s  %s", labelWidth, "", line)
		}
	}
	return result.String()
}

func writeSummary(writer io.Writer, title string, entries ...summaryEntry) error {
	if len(entries) == 0 {
		_, err := fmt.Fprintln(writer, title)
		return err
	}
	_, err := fmt.Fprintf(writer, "%s\n\n%s\n", title, formatSummary(entries...))
	return err
}

func yesNo(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func runHuhForm(command *cobra.Command, options *uiOptions, form *huh.Form) error {
	form = form.
		WithInput(command.InOrStdin()).
		WithOutput(command.ErrOrStderr()).
		WithAccessible(options.accessible)
	if !options.colorEnabled(command.ErrOrStderr()) {
		form = form.
			WithTheme(spacedPromptTheme(huh.ThemeFunc(huh.ThemeBase))).
			WithProgramOptions(tea.WithColorProfile(colorprofile.ASCII))
	} else {
		form = form.WithTheme(spacedPromptTheme(huh.ThemeFunc(huh.ThemeCharm)))
		if options.color == "always" {
			form = form.WithProgramOptions(tea.WithColorProfile(colorprofile.TrueColor))
		}
	}
	return form.RunWithContext(command.Context())
}

type progressRun struct {
	context  context.Context
	cancel   context.CancelFunc
	reporter progress.Reporter
	program  *tea.Program
	done     chan struct{}
	stop     sync.Once
}

func startProgress(command *cobra.Command, options *uiOptions) *progressRun {
	ctx, cancel := context.WithCancel(command.Context())
	run := &progressRun{context: ctx, cancel: cancel}
	if options == nil || options.noProgress || os.Getenv("TERM") == "dumb" || !isTerminal(command.ErrOrStderr()) {
		return run
	}

	model := newProgressModel(cancel, options.colorEnabled(command.ErrOrStderr()))
	input := io.Reader(nil)
	if isTerminal(command.InOrStdin()) {
		input = command.InOrStdin()
	}
	programOptions := []tea.ProgramOption{
		tea.WithInput(input),
		tea.WithOutput(command.ErrOrStderr()),
		tea.WithoutSignalHandler(),
	}
	if !options.colorEnabled(command.ErrOrStderr()) {
		programOptions = append(programOptions, tea.WithColorProfile(colorprofile.ASCII))
	} else if options.color == "always" {
		programOptions = append(programOptions, tea.WithColorProfile(colorprofile.TrueColor))
	}
	run.program = tea.NewProgram(model, programOptions...)
	run.done = make(chan struct{})
	run.reporter = progress.ReporterFunc(func(event progress.Event) {
		run.program.Send(progressEventMsg(event))
	})
	go func() {
		_, _ = run.program.Run()
		close(run.done)
	}()
	return run
}

func (run *progressRun) Context() context.Context {
	return run.context
}

func (run *progressRun) Reporter() progress.Reporter {
	return run.reporter
}

func (run *progressRun) Stop() {
	if run == nil {
		return
	}
	run.stop.Do(func() {
		if run.program != nil {
			run.program.Send(progressFinishedMsg{})
			<-run.done
		}
		run.cancel()
	})
}

type progressEventMsg progress.Event
type progressFinishedMsg struct{}

type progressRow struct {
	event    progress.Event
	stages   map[progress.Phase]progress.Event
	partName string
	started  time.Time
	changed  time.Time
}

type progressModel struct {
	spinner  spinner.Model
	bar      progressbar.Model
	rows     map[string]progressRow
	order    []string
	finished bool
	cancel   context.CancelFunc
	color    bool
}

func newProgressModel(cancel context.CancelFunc, colorEnabled bool) progressModel {
	spin := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	bar := progressbar.New(progressbar.WithWidth(24), progressbar.WithoutPercentage())
	if colorEnabled {
		spin.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4"))
	} else {
		bar.FullColor = lipgloss.NoColor{}
		bar.EmptyColor = lipgloss.NoColor{}
	}
	return progressModel{
		spinner: spin,
		bar:     bar,
		rows:    make(map[string]progressRow),
		cancel:  cancel,
		color:   colorEnabled,
	}
}

func (model progressModel) Init() tea.Cmd {
	return model.spinner.Tick
}

func (model progressModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case progressEventMsg:
		event := progress.Event(message)
		key, partName := progressRowKey(event)
		row, exists := model.rows[key]
		if !exists {
			row.started = time.Now()
			row.changed = row.started
			model.order = append(model.order, key)
		} else if row.done() && !event.Done && event.Current == 0 {
			row.started = time.Now()
			row.changed = row.started
		} else if event.Current > row.event.Current || event.Detail != row.event.Detail {
			row.changed = time.Now()
		}
		row.event = event
		if partName != "" {
			row.partName = partName
			if row.stages == nil {
				row.stages = make(map[progress.Phase]progress.Event)
			}
			if event.Phase == progress.PhaseUploadPrepare || event.Phase == progress.PhaseUpload {
				if _, stageStarted := row.stages[event.Phase]; !stageStarted {
					row.started = time.Now()
				}
			}
			row.stages[event.Phase] = event
		}
		model.rows[key] = row
		model.trimRows()
		return model, nil
	case progressFinishedMsg:
		completed := model.completedOutput()
		model.finished = true
		if completed == "" {
			return model, tea.Quit
		}
		return model, tea.Sequence(tea.Println(completed), tea.Quit)
	case tea.KeyPressMsg:
		if message.Keystroke() == "ctrl+c" {
			model.cancel()
			model.finished = true
			return model, tea.Quit
		}
	case tea.WindowSizeMsg:
		width := message.Width / 3
		if width < 10 {
			width = 10
		}
		if width > 30 {
			width = 30
		}
		model.bar.SetWidth(width)
	}
	var command tea.Cmd
	model.spinner, command = model.spinner.Update(message)
	return model, command
}

func (model *progressModel) trimRows() {
	for len(model.order) > 6 {
		removeAt := -1
		for index, key := range model.order {
			if model.rows[key].done() {
				removeAt = index
				break
			}
		}
		if removeAt < 0 {
			return
		}
		delete(model.rows, model.order[removeAt])
		model.order = append(model.order[:removeAt], model.order[removeAt+1:]...)
	}
}

func (model progressModel) View() tea.View {
	if model.finished || len(model.rows) == 0 {
		return tea.NewView("")
	}
	return tea.NewView(model.renderRows(false))
}

func (model progressModel) completedOutput() string {
	return model.renderRows(true)
}

func (model progressModel) renderRows(completedOnly bool) string {
	var lines []string
	for _, key := range model.order {
		row := model.rows[key]
		if completedOnly && !row.done() {
			continue
		}
		lines = append(lines, model.renderRow(row))
	}
	return strings.Join(lines, "\n")
}

func (model progressModel) renderRow(row progressRow) string {
	if row.partName != "" {
		return model.renderArchivePartRow(row)
	}
	return model.renderEventRow(row.event, row.started, row.changed, phaseLabel(row.event.Phase))
}

func (model progressModel) renderArchivePartRow(row progressRow) string {
	event := row.event
	detail := row.packingStatus()
	packaged, packaging := row.stages[progress.PhasePackage]
	if upload, exists := row.stages[progress.PhaseUpload]; exists && (!packaging || packaged.Done) {
		event = upload
		if upload.Done {
			detail += " · Upload ✓"
		} else {
			detail += " · Uploading"
		}
	} else if preparation, exists := row.stages[progress.PhaseUploadPrepare]; exists {
		event = preparation
		stage := preparation.Detail
		if stage == "" {
			stage = "Preparing multipart upload"
		}
		detail += " · " + stage
	} else if packaging {
		event = packaged
		if spooled, spooling := row.stages[progress.PhaseSpool]; spooling {
			if spooled.Current > 0 {
				detail += fmt.Sprintf(" · %s staged", humanBytes(spooled.Current))
			} else {
				detail += " · Staging for upload"
			}
		} else if _, uploading := row.stages[progress.PhaseUpload]; uploading {
			detail += " · Uploading"
		}
	} else if spooled, exists := row.stages[progress.PhaseSpool]; exists {
		event = spooled
		detail = "Staging for upload"
	}
	event.Object = row.partName
	event.Detail = detail
	event.Done = row.done()
	return model.renderEventRow(event, row.started, row.changed, "Archive part")
}

func (row progressRow) packingStatus() string {
	packaged, exists := row.stages[progress.PhasePackage]
	if !exists {
		return "Packing"
	}
	if packaged.Done || (packaged.Total > 0 && packaged.Current >= packaged.Total) {
		return "Packing ✓"
	}
	if packaged.Total > 0 {
		percent := 100 * float64(packaged.Current) / float64(packaged.Total)
		return fmt.Sprintf("Packing %.0f%%", min(percent, 100))
	}
	return "Packing"
}

func (model progressModel) renderEventRow(event progress.Event, started, changed time.Time, label string) string {
	mark := model.spinner.View()
	if event.Done {
		mark = "✓"
		if model.color {
			mark = lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Render(mark)
		}
	}
	if model.color {
		label = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7D56F4")).Render(label)
	}
	object := event.Object
	if object != "" {
		object = "  " + object
	}

	amount := ""
	if event.Total > 0 {
		percent := float64(event.Current) / float64(event.Total)
		if percent > 1 {
			percent = 1
		}
		amount = fmt.Sprintf("  %s  %s", model.bar.ViewAs(percent), progressAmount(event))
		if !event.Done && event.Current > 0 && event.Current < event.Total {
			elapsed := time.Since(started)
			if elapsed > 0 {
				rate := float64(event.Current) / elapsed.Seconds()
				remaining := float64(event.Total-event.Current) / rate
				if rate > 0 && remaining >= 0 {
					amount += fmt.Sprintf("  %s/s  ETA %s", progressRate(event.Phase, rate), compactDuration(time.Duration(remaining*float64(time.Second))))
				}
			}
		}
	} else if event.Current > 0 {
		if progressUsesItems(event.Phase) {
			amount = fmt.Sprintf("  %d items", event.Current)
		} else {
			amount = fmt.Sprintf("  %s", humanBytes(event.Current))
		}
	}
	currentItem := compactProgressDetail(event.Detail)
	if currentItem != "" {
		currentItem = "  · " + currentItem
	}
	if !event.Done && event.Phase == progress.PhaseVerify && !changed.IsZero() && time.Since(changed) >= 5*time.Second {
		currentItem += "  · Waiting for source I/O " + compactDuration(time.Since(changed))
	}
	return fmt.Sprintf("%s %s%s%s%s", mark, label, object, amount, currentItem)
}

func (row progressRow) done() bool {
	if row.partName == "" {
		return row.event.Done
	}
	if upload, exists := row.stages[progress.PhaseUpload]; exists {
		return upload.Done
	}
	if _, exists := row.stages[progress.PhaseSpool]; exists {
		return false
	}
	if _, exists := row.stages[progress.PhaseUploadPrepare]; exists {
		return false
	}
	packaged, exists := row.stages[progress.PhasePackage]
	return exists && packaged.Done
}

func progressRowKey(event progress.Event) (string, string) {
	if partName, ok := archivePartName(event); ok {
		return "archive-part\x00" + partName, partName
	}
	return string(event.Phase) + "\x00" + event.Object, ""
}

func archivePartName(event progress.Event) (string, bool) {
	switch event.Phase {
	case progress.PhasePackage, progress.PhaseSpool, progress.PhaseUploadPrepare, progress.PhaseUpload:
	default:
		return "", false
	}
	cleaned := path.Clean("/" + strings.TrimSpace(event.Object))
	if path.Base(path.Dir(cleaned)) != "data" {
		return "", false
	}
	name := path.Base(cleaned)
	number := strings.TrimSuffix(strings.TrimPrefix(name, "part-"), ".zip")
	if number == "" || name != "part-"+number+".zip" {
		return "", false
	}
	for _, character := range number {
		if character < '0' || character > '9' {
			return "", false
		}
	}
	return name, true
}

func progressAmount(event progress.Event) string {
	if progressUsesItems(event.Phase) {
		return fmt.Sprintf("%d/%d", event.Current, event.Total)
	}
	return fmt.Sprintf("%s/%s", humanBytes(event.Current), humanBytes(event.Total))
}

func progressRate(phase progress.Phase, rate float64) string {
	if progressUsesItems(phase) {
		return fmt.Sprintf("%.1f items", rate)
	}
	return humanBytes(int64(rate))
}

func progressUsesItems(phase progress.Phase) bool {
	switch phase {
	case progress.PhaseConnect,
		progress.PhaseList,
		progress.PhaseScan,
		progress.PhaseDetect,
		progress.PhaseInventory,
		progress.PhasePrepare,
		progress.PhaseDelete,
		progress.PhasePublish:
		return true
	default:
		return false
	}
}

func compactProgressDetail(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	const maxRunes = 64
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	const prefixRunes = 24
	return string(runes[:prefixRunes]) + "…" + string(runes[len(runes)-(maxRunes-prefixRunes-1):])
}

func compactDuration(value time.Duration) string {
	if value < time.Second {
		return "<1s"
	}
	if value > 99*time.Hour {
		return ">99h"
	}
	return value.Round(time.Second).String()
}

func phaseLabel(phase progress.Phase) string {
	labels := map[progress.Phase]string{
		progress.PhaseConnect:       "Connecting",
		progress.PhaseList:          "Listing objects",
		progress.PhaseScan:          "Scanning",
		progress.PhaseDetect:        "Detecting formats",
		progress.PhaseHash:          "Hashing",
		progress.PhaseInventory:     "Inventory",
		progress.PhasePrepare:       "Prepared run",
		progress.PhasePackage:       "Packaging",
		progress.PhaseModernize:     "Modernizing",
		progress.PhaseModernizeFile: "Job",
		progress.PhaseConvert:       "Converting",
		progress.PhaseValidate:      "Validating outputs",
		progress.PhasePublish:       "Publishing outputs",
		progress.PhaseSpool:         "Preparing upload",
		progress.PhaseUploadPrepare: "Preparing multipart",
		progress.PhaseUpload:        "Uploading",
		progress.PhaseDownload:      "Downloading",
		progress.PhaseVerify:        "Verifying",
		progress.PhaseRestore:       "Restoring",
		progress.PhaseDelete:        "Deleting",
	}
	if label := labels[phase]; label != "" {
		return label
	}
	return string(phase)
}
