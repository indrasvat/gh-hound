package failure

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/theme"
	"github.com/indrasvat/gh-hound/internal/tui/icons"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestAnnotationSeverity(t *testing.T) {
	st := stylesFor(theme.Theme{}.OrBramble())
	for _, tc := range []struct{ level, style, glyph string }{
		{"warning", theme.Fg(theme.Theme{}.OrBramble().Warn), icons.ActionRequired},
		{"notice", theme.Fg(theme.Theme{}.OrBramble().Info), icons.Neutral},
		{"failure", st.fail, icons.Failure},
	} {
		row := annotationLine(st, model.Annotation{Level: tc.level, Message: "message"}, 80)
		if !strings.HasPrefix(row, tc.style+tc.glyph) || tc.level != "failure" && strings.Contains(row, icons.Failure) {
			t.Errorf("%s: %q, want prefix %q", tc.level, row, tc.style+tc.glyph)
		}
	}
}

func TestAnnotationRowsDeduplicateAndHideSyntheticLocation(t *testing.T) {
	a := model.Annotation{Level: "warning", Path: ".github", StartLine: 273, Message: "internal/settings/settings.go:273: deprecation"}
	b := a
	b.Title = "another copy"
	report := usecase.FailureReport{Annotations: []model.Annotation{a, b}}
	view := ansi.Strip(View(NewModel("example/anvaya", 5, report), 80))
	if strings.Count(view, a.Message) != 1 {
		t.Errorf("want one warning row, got:\n%s", view)
	}
	if strings.Contains(view, ".github:273") {
		t.Errorf("synthetic annotation location shown:\n%s", view)
	}
}
