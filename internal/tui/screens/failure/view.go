package failure

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/logs"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/numfmt"
	"github.com/indrasvat/gh-hound/internal/theme"
	"github.com/indrasvat/gh-hound/internal/tui/icons"
	flakesscreen "github.com/indrasvat/gh-hound/internal/tui/screens/flakes"
	logscreen "github.com/indrasvat/gh-hound/internal/tui/screens/log"
)

var exitCodeRE = regexp.MustCompile(`exit code (\d+)`)
var gotWantRE = regexp.MustCompile(`^(.*?): got ("[^"]*") want ("[^"]*")(.*)$`)

func View(m Model, width int) string {
	return ViewSize(m, width, 0)
}

// ViewSize draws the excerpt lines that fit in height (0: all of them), so
// the error-window header counts what is on screen; the flake panel gets
// what is left.
func ViewSize(m Model, width, height int) string {
	if width <= 0 {
		width = 80
	}
	m.Height = height
	m = m.fit()
	excerptRows, _ := m.drawn()
	st := stylesFor(m.Theme.OrBramble())
	lines := []string{
		fitANSI(header(m), width),
		annotationHeader(st, width),
	}
	for _, annotation := range m.Report.Annotations {
		lines = append(lines, annotationLine(st, annotation, width))
	}
	lines = append(lines, errorHeader(st, m, excerptRows, width))
	for _, line := range m.Excerpt[:excerptRows] {
		if !m.ShowTimestamps {
			line.Text = logs.StripTimestamp(line.Text)
		}
		lines = append(lines, logLine(st, line, width))
	}
	if excerptRows == len(m.Excerpt) {
		panel := flakePanel(st, m, width)
		if room := height - len(lines); height > 0 && len(panel) > room {
			// cut the panel, never the counted rows, as the frame would
			panel = panel[:max(room, 0)]
			if room > 0 {
				panel[room-1] = "…"
			}
		}
		lines = append(lines, panel...)
	}
	return strings.Join(lines, "\n")
}

// drawn counts what ViewSize draws at m.Height: excerpt rows, and the
// evidence rows of the flake panel that survive its cut.
func (m Model) drawn() (excerptRows, evidenceRows int) {
	excerptRows = len(m.Excerpt)
	if m.Height <= 0 {
		if m.Flake != nil {
			evidenceRows = len(m.Flake.Evidence)
		}
		return excerptRows, evidenceRows
	}
	used := m.chrome()
	excerptRows = min(excerptRows, max(m.Height-used, 0))
	if excerptRows < len(m.Excerpt) || m.Flake == nil {
		return excerptRows, 0
	}
	// The panel is a blank line, its header, the evidence rows and a hint;
	// a cut replaces its last drawn row with "…".
	room := m.Height - used - excerptRows
	evidenceRows = len(m.Flake.Evidence)
	if 3+evidenceRows > room {
		evidenceRows = max(room-3, 0)
	}
	return excerptRows, evidenceRows
}

// chrome is the rows drawn above the excerpt: the header, "Annotations",
// one row per annotation and the error-window header.
func (m Model) chrome() int { return 3 + len(m.Report.Annotations) }

// flakePanel renders the scent panel once the async verdict lands.
// The focused pane is marked with the cursor glyph: tab moves focus,
// j/k drives whichever pane holds it.
func flakePanel(st styles, m Model, width int) []string {
	if m.Flake == nil {
		return nil
	}
	flake := *m.Flake
	header := colorize(st.run, icons.Flake+" seen this one before: ") +
		colorize(st.fg, fmt.Sprintf("%s flaked %d of last %d runs", flake.Job, flake.FlakedRuns, m.FlakeWindow)) +
		colorize(st.dim, fmt.Sprintf(" (%s · score %.2f)", flake.Verdict, flake.Score))
	lines := []string{
		"",
		fitANSI(focusMark(st, m.PanelFocus)+header, width),
	}
	selected := -1
	if m.PanelFocus {
		selected = m.PanelSelected
	}
	for _, row := range flakesscreen.EvidenceRows(m.Theme.OrBramble(), flake.Evidence, selected) {
		lines = append(lines, fitANSI(row, width))
	}
	hint := "⇥ inspect evidence"
	if m.PanelFocus {
		hint = "j/k move · ⏎ open run · ⇥ back to excerpt"
	}
	lines = append(lines, fitANSI(colorize(st.dim, "  "+hint), width))
	return lines
}

// focusMark renders the theme focus marker for the pane that owns
// j/k.
func focusMark(st styles, focused bool) string {
	if focused {
		return colorize(st.ok, "▌")
	}
	return " "
}

func header(m Model) string {
	parts := []string{"…", icons.Breadcrumb}
	if name := strings.TrimSpace(m.Report.Job.Name); name != "" {
		parts = append(parts, name, icons.Breadcrumb)
	} else if m.Report.Job.ID > 0 {
		parts = append(parts, fmt.Sprintf("job %d", m.Report.Job.ID), icons.Breadcrumb)
	}
	parts = append(parts, icons.Failure)
	if step, ok := failedStep(m); ok {
		if strings.TrimSpace(step.Name) != "" {
			parts = append(parts, step.Name)
		}
		if step.Number > 0 {
			parts = append(parts, "·", fmt.Sprintf("step %d", step.Number))
		}
	} else {
		parts = append(parts, "failed step unavailable")
	}
	if code := exitCode(m); code != "" {
		parts = append(parts, "·", "exit "+code)
	}
	return strings.Join(parts, " ")
}

func annotationHeader(st styles, width int) string {
	return fitANSI(colorize(st.dim, "Annotations"), width)
}

func annotationLine(st styles, annotation model.Annotation, width int) string {
	glyph, color := icons.Neutral, st.info
	switch annotation.Level {
	case "failure":
		glyph, color = icons.Failure, st.fail
	case "warning":
		glyph, color = icons.ActionRequired, st.warn
	}
	value := colorize(color, glyph) + " "
	path := annotation.Path
	if path != "" && path != ".github" {
		if line := annotationLineNumber(annotation); line > 0 {
			path = fmt.Sprintf("%s:%d", path, line)
		}
		value += colorize(st.path, path) + "  "
	}
	value += colorize(st.fgSoft, strings.Join(strings.Fields(annotation.Message), " "))
	return fitANSI(value, width)
}

func errorHeader(st styles, m Model, drawn, width int) string {
	left := colorize(st.dim, fmt.Sprintf("error window · %d of %s lines", drawn, numfmt.Group(totalLines(m))))
	if m.Flake != nil {
		// Two focusable panes exist: mark the one that owns j/k.
		left = focusMark(st, !m.PanelFocus) + left
	}
	right := colorize(st.ok, "⤓ expand full log (l)")
	return backgroundSafe(joinRightANSI(left, right, width), width, st.fg, st.surfaceBG)
}

func logLine(st styles, line logs.Line, width int) string {
	gutter := colorize(st.line2, fmt.Sprintf("%03d", line.Number))
	value := gutter + " " + logscreen.TerminalSafe(renderLogText(st, line.Text))
	if isHitLine(line.Text) {
		return backgroundSafe(value, width, st.fg, st.runTintBG)
	}
	return fitANSI(value, width)
}

func renderLogText(st styles, text string) string {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "17:"):
		parts := strings.Fields(text)
		if len(parts) > 1 {
			return colorize(st.dim, parts[0]) + " " + colorize(st.info, strings.Join(parts[1:], " "))
		}
	case isHitLine(text):
		return renderGotWant(st, text)
	case strings.Contains(text, "##[error]"):
		return strings.Replace(text, "##[error]", colorize(st.fail, "##[error]"), 1)
	case strings.Contains(text, "--- FAIL") || strings.HasPrefix(text, "FAIL "):
		return colorize(st.fail, text)
	case strings.HasPrefix(text, "ok "):
		return colorize(st.ok, "ok") + strings.TrimPrefix(text, "ok")
	}
	return text
}

func renderGotWant(st styles, text string) string {
	text = strings.TrimSpace(text)
	match := gotWantRE.FindStringSubmatch(text)
	if len(match) != 5 {
		return text
	}
	return colorize(st.path, match[1]) + ": got " + colorize(st.ok, match[2]) + " want " + colorize(st.fail, match[3]) + match[4]
}

func isHitLine(text string) bool {
	return strings.Contains(text, " got ") && strings.Contains(text, " want ")
}

func failedStep(m Model) (model.Step, bool) {
	for _, step := range m.Report.Job.Steps {
		if step.Conclusion.Failing() {
			return step, true
		}
	}
	if len(m.Report.Job.Steps) > 0 {
		return m.Report.Job.Steps[0], true
	}
	return model.Step{}, false
}

func exitCode(m Model) string {
	for _, line := range m.Report.Log.Failure.Lines {
		if match := exitCodeRE.FindStringSubmatch(line.Text); len(match) == 2 {
			return match[1]
		}
	}
	return ""
}

func totalLines(m Model) int {
	if m.TotalLines > 0 {
		return m.TotalLines
	}
	total := len(m.Report.Log.Lines) - 2
	if total < len(m.Excerpt) {
		return len(m.Excerpt)
	}
	return total
}

func fitANSI(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(value) <= width {
		return value
	}
	if width == 1 {
		return "…"
	}
	return ansi.Truncate(value, width, "…")
}

func colorize(sgr, value string) string {
	return sgr + value + sgrReset
}

func joinRightANSI(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	right = fitANSI(right, width)
	leftWidth := max(width-ansi.StringWidth(right)-2, 1)
	left = fitANSI(left, leftWidth)
	spaces := max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return left + strings.Repeat(" ", spaces) + right
}

func padANSI(value string, width int) string {
	return value + strings.Repeat(" ", max(width-ansi.StringWidth(value), 0))
}

func backgroundSafe(value string, width int, fg string, bg string) string {
	value = padANSI(fitANSI(value, width), width)
	style := fg + bg
	value = strings.ReplaceAll(value, sgrReset, sgrReset+style)
	return style + value + sgrReset
}

// styles are the theme's tokens as SGR sequences, resolved once per
// frame so T recolours the failure view.
type styles struct {
	ok, run, fail, warn, info, dim, fg, fgSoft, line2 string
	path, surfaceBG, runTintBG                        string
}

func stylesFor(th theme.Theme) styles {
	info := theme.Fg(th.Info)
	return styles{
		ok: theme.Fg(th.OK), run: theme.Fg(th.Run), fail: theme.Fg(th.Fail), warn: theme.Fg(th.Warn), info: info,
		dim: theme.Fg(th.Dim), fg: theme.Fg(th.FG), fgSoft: theme.Fg(th.FGSoft), line2: theme.Fg(th.Line2),
		path: info + sgrUnderline, surfaceBG: theme.Bg(th.Surface), runTintBG: theme.Bg(th.RunTint),
	}
}

const (
	sgrReset     = "\x1b[0m"
	sgrUnderline = "\x1b[4m"
)
