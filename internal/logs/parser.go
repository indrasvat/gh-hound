package logs

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type TokenClass string

const (
	ClassTimestamp TokenClass = "timestamp"
	ClassCommand   TokenClass = "command"
	ClassOK        TokenClass = "ok"
	ClassFail      TokenClass = "fail"
	ClassWarn      TokenClass = "warn"
	ClassPath      TokenClass = "path"
	ClassString    TokenClass = "string"
	ClassWant      TokenClass = "want"
	ClassNumber    TokenClass = "number"
)

type Document struct {
	Lines       []Line
	Folds       []Fold
	Commands    []Command
	Annotations []Annotation
	Masks       []string
	Failure     FailureWindow
}

type Line struct {
	Number int
	Text   string
	Tokens []Token
}

type Token struct {
	Class TokenClass
	Text  string
	Start int
	End   int
}

type Fold struct {
	Title          string
	StartLine      int
	EndLine        int
	Depth          int
	CollapsedCount int
}

type Command struct {
	Name       string
	Properties map[string]string
	Message    string
	Line       int
	Legacy     bool
}

type Annotation struct {
	Level       string
	Message     string
	Path        string
	Title       string
	StartLine   int
	EndLine     int
	StartColumn int
	EndColumn   int
	Line        int
}

type FailureWindow struct {
	Found      bool
	AnchorLine int
	StartLine  int
	EndLine    int
	Lines      []Line
}

var (
	timestampRE  = regexp.MustCompile(`\b(?:\d{4}-\d{2}-\d{2}T)?\d{2}:\d{2}:\d{2}(?:\.\d+)?Z\b`)
	pathRE       = regexp.MustCompile(`\b[\w./-]+\.go:\d+\b`)
	locationRE   = regexp.MustCompile(`^(?:[A-Za-z]:)?[^\s:]*[A-Za-z_./\\][^\s:]*:\d+:\d+:\s*`)
	codedErrorRE = regexp.MustCompile(`^error\[[A-Z]\d+\]:`)
	makeErrorRE  = regexp.MustCompile(`^g?make(?:\[\d+\])?: \*\*\* (?:\[.*\] )?Error \d+$`)
	quotedRE     = regexp.MustCompile(`"[^"]*"`)
	numberRE     = regexp.MustCompile(`\b\d+\b`)
)

func Parse(raw string) Document {
	var lines []Line
	var folds []Fold
	var stack []Fold
	var commands []Command
	var annotations []Annotation
	var masks []string
	var maskReplacer *strings.Replacer
	var stoppedCommandToken string

	for chunk := range strings.Lines(raw) {
		text := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(chunk, "\n"), "\r"), "\ufeff")
		lineNumber := len(lines) + 1
		commandText := CommandText(text)

		if stoppedCommandToken != "" {
			if commandText == "::"+stoppedCommandToken+"::" {
				stoppedCommandToken = ""
			}
			visibleText := redactWith(text, maskReplacer)
			lines = append(lines, Line{
				Number: lineNumber,
				Text:   visibleText,
				Tokens: tokenize(visibleText),
			})
			continue
		}

		if command, ok := parseCommand(commandText, lineNumber); ok {
			if command.Name == "endgroup" {
				if len(stack) > 0 {
					fold := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					fold.EndLine = len(lines)
					fold.CollapsedCount = max(0, fold.EndLine-fold.StartLine)
					folds = append(folds, fold)
				}
				continue
			}

			if command.Name == "add-mask" {
				masks = addMasks(masks, command.Message)
				maskReplacer = newMaskReplacer(masks)
				command.Message = "***"
			} else {
				command.Message = redactWith(command.Message, maskReplacer)
			}
			for key, value := range command.Properties {
				command.Properties[key] = redactWith(value, maskReplacer)
			}
			commands = append(commands, command)

			visibleText := redactCommandLine(text, commandText, command, maskReplacer)
			line := Line{
				Number: lineNumber,
				Text:   visibleText,
				Tokens: tokenize(visibleText),
			}
			lines = append(lines, line)

			switch command.Name {
			case "group":
				stack = append(stack, Fold{
					Title:     strings.TrimSpace(command.Message),
					StartLine: line.Number,
					Depth:     len(stack),
				})
			case "notice", "warning", "error":
				annotations = append(annotations, annotationFromCommand(command))
			case "stop-commands":
				stoppedCommandToken = command.Message
			}
			continue
		}

		if strings.HasPrefix(commandText, "##[endgroup]") {
			if len(stack) > 0 {
				fold := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				fold.EndLine = len(lines)
				fold.CollapsedCount = max(0, fold.EndLine-fold.StartLine)
				folds = append(folds, fold)
			}
			continue
		}

		visibleText := redactWith(text, maskReplacer)
		line := Line{
			Number: lineNumber,
			Text:   visibleText,
			Tokens: tokenize(visibleText),
		}
		lines = append(lines, line)

		if after, ok := strings.CutPrefix(commandText, "##[group]"); ok {
			stack = append(stack, Fold{
				Title:     strings.TrimSpace(after),
				StartLine: line.Number,
				Depth:     len(stack),
			})
		}
	}
	for len(stack) > 0 {
		fold := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		fold.EndLine = len(lines)
		fold.CollapsedCount = max(0, fold.EndLine-fold.StartLine)
		folds = append(folds, fold)
	}
	sort.SliceStable(folds, func(i, j int) bool {
		return folds[i].StartLine < folds[j].StartLine
	})

	return Document{
		Lines:       lines,
		Folds:       folds,
		Commands:    commands,
		Annotations: annotations,
		Masks:       masks,
		Failure:     extractFailure(lines, folds),
	}
}

// CommandText is a line without its runner timestamp, as workflow commands
// are matched.
func CommandText(text string) string {
	if end, ok := timestampPrefixEnd(text); ok && end < len(text) {
		return strings.TrimLeft(text[end:], " \t")
	}
	return text
}

func timestampPrefixEnd(text string) (int, bool) {
	if len(text) < len("00:00:00Z") {
		return 0, false
	}
	switch {
	case len(text) >= len("0000-00-00T00:00:00Z") &&
		isDigit(text[0]) && isDigit(text[1]) && isDigit(text[2]) && isDigit(text[3]) &&
		text[4] == '-' && isDigit(text[5]) && isDigit(text[6]) &&
		text[7] == '-' && isDigit(text[8]) && isDigit(text[9]) &&
		text[10] == 'T':
		if z := strings.IndexByte(text[:min(len(text), 40)], 'Z'); z >= len("0000-00-00T00:00:00Z")-1 {
			return z + 1, true
		}
	case isDigit(text[0]) && isDigit(text[1]) &&
		text[2] == ':' && isDigit(text[3]) && isDigit(text[4]) &&
		text[5] == ':' && isDigit(text[6]) && isDigit(text[7]):
		if z := strings.IndexByte(text[:min(len(text), 24)], 'Z'); z >= len("00:00:00Z")-1 {
			return z + 1, true
		}
	}
	return 0, false
}

func isDigit(value byte) bool {
	return value >= '0' && value <= '9'
}

func parseCommand(text string, lineNumber int) (Command, bool) {
	if command, ok := parseModernCommand(text, lineNumber); ok {
		return command, true
	}
	return parseLegacyCommand(text, lineNumber)
}

func parseModernCommand(text string, lineNumber int) (Command, bool) {
	if !strings.HasPrefix(text, "::") {
		return Command{}, false
	}
	end := strings.Index(text[2:], "::")
	if end < 0 {
		return Command{}, false
	}
	header := text[2 : 2+end]
	message := text[2+end+2:]
	name, properties := parseCommandHeader(header, ",")
	if name == "" {
		return Command{}, false
	}
	return Command{
		Name:       name,
		Properties: properties,
		Message:    decodeWorkflowData(message),
		Line:       lineNumber,
	}, true
}

func parseLegacyCommand(text string, lineNumber int) (Command, bool) {
	if !strings.HasPrefix(text, "##[") {
		return Command{}, false
	}
	end := strings.IndexByte(text, ']')
	if end < 0 {
		return Command{}, false
	}
	header := text[3:end]
	message := text[end+1:]
	name, properties := parseCommandHeader(header, ",;")
	if name == "" {
		return Command{}, false
	}
	return Command{
		Name:       name,
		Properties: properties,
		Message:    decodeWorkflowData(message),
		Line:       lineNumber,
		Legacy:     true,
	}, true
}

func parseCommandHeader(header, separators string) (string, map[string]string) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", nil
	}
	name := header
	propertiesText := ""
	if index := strings.IndexAny(header, " \t"); index >= 0 {
		name = header[:index]
		propertiesText = strings.TrimSpace(header[index+1:])
	}
	name = strings.ToLower(strings.TrimSpace(name))
	properties := make(map[string]string)
	for _, property := range splitAny(propertiesText, separators) {
		key, value, ok := strings.Cut(property, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" {
			continue
		}
		properties[key] = decodeWorkflowProperty(strings.TrimSpace(value))
	}
	return name, properties
}

func splitAny(text, separators string) []string {
	if text == "" {
		return nil
	}
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune(separators, r)
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func decodeWorkflowData(text string) string {
	return replaceEscapes(text, []string{"%0D", "\r", "%0A", "\n", "%25", "%"})
}

func decodeWorkflowProperty(text string) string {
	return replaceEscapes(text, []string{"%0D", "\r", "%0A", "\n", "%3A", ":", "%2C", ",", "%25", "%"})
}

func replaceEscapes(text string, pairs []string) string {
	for i := 0; i < len(pairs); i += 2 {
		text = replaceEscape(text, pairs[i], pairs[i+1])
	}
	return text
}

func replaceEscape(text, old, new string) string {
	text = strings.ReplaceAll(text, old, new)
	return strings.ReplaceAll(text, strings.ToLower(old), new)
}

func addMasks(masks []string, value string) []string {
	seen := make(map[string]struct{}, len(masks)+4)
	for _, mask := range masks {
		seen[mask] = struct{}{}
	}
	for _, candidate := range append([]string{value}, strings.Fields(value)...) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		masks = append(masks, candidate)
	}
	sort.SliceStable(masks, func(i, j int) bool {
		return len(masks[i]) > len(masks[j])
	})
	return masks
}

func redactCommandLine(text, _ string, _ Command, replacer *strings.Replacer) string {
	return redactWith(text, replacer)
}

func newMaskReplacer(masks []string) *strings.Replacer {
	if len(masks) == 0 {
		return nil
	}
	pairs := make([]string, 0, len(masks)*2)
	for _, mask := range masks {
		if mask == "" {
			continue
		}
		pairs = append(pairs, mask, "***")
	}
	if len(pairs) == 0 {
		return nil
	}
	return strings.NewReplacer(pairs...)
}

func redactWith(text string, replacer *strings.Replacer) string {
	if text == "" || replacer == nil {
		return text
	}
	return replacer.Replace(text)
}

func annotationFromCommand(command Command) Annotation {
	return Annotation{
		Level:       command.Name,
		Message:     command.Message,
		Path:        property(command.Properties, "file", ".github"),
		Title:       property(command.Properties, "title", ""),
		StartLine:   propertyInt(command.Properties, "line", 1),
		EndLine:     propertyInt(command.Properties, "endline", 1),
		StartColumn: propertyInt(command.Properties, "col", 0),
		EndColumn:   propertyInt(command.Properties, "endcolumn", 0),
		Line:        command.Line,
	}
}

func property(properties map[string]string, key, fallback string) string {
	if properties == nil {
		return fallback
	}
	if value, ok := properties[strings.ToLower(key)]; ok && value != "" {
		return value
	}
	return fallback
}

func propertyInt(properties map[string]string, key string, fallback int) int {
	value := property(properties, key, "")
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func tokenize(text string) []Token {
	tokens := make([]Token, 0, 4)
	add := func(class TokenClass, start, end int) {
		if start < 0 || end <= start || start >= len(text) || end > len(text) {
			return
		}
		tokens = append(tokens, Token{Class: class, Text: text[start:end], Start: start, End: end})
	}
	if loc := timestampRE.FindStringIndex(text); loc != nil {
		add(ClassTimestamp, loc[0], loc[1])
	}
	if index := strings.Index(text, "go test"); index >= 0 {
		add(ClassCommand, index, len(text))
	} else if index := strings.Index(text, "$ "); index >= 0 && strings.TrimSpace(text[:index]) == "" {
		add(ClassCommand, index, len(text))
	}
	if strings.HasPrefix(text, "ok") || strings.Contains(text, "--- PASS") || strings.TrimSpace(text) == "PASS" {
		index := strings.Index(text, "ok")
		if index < 0 {
			index = strings.Index(text, "PASS")
		}
		add(ClassOK, index, index+len(firstTokenAt(text, index)))
	} else if index := strings.Index(text, " ok "); index >= 0 {
		start := index + 1
		add(ClassOK, start, start+len(firstTokenAt(text, start)))
	}
	if strings.Contains(text, "##[warning") || strings.Contains(text, "::warning") || strings.Contains(text, "WARN") || strings.Contains(text, "--- SKIP") {
		add(ClassWarn, 0, len(text))
	}
	if isFailureText(text) {
		add(ClassFail, 0, len(text))
	}
	for _, loc := range pathRE.FindAllStringIndex(text, -1) {
		add(ClassPath, loc[0], loc[1])
	}
	for _, loc := range quotedRE.FindAllStringIndex(text, -1) {
		add(ClassString, loc[0], loc[1])
	}
	if strings.Contains(text, " want ") {
		index := strings.Index(text, " want ") + 1
		add(ClassWant, index, len(text))
	}
	if strings.Contains(text, "exit code") {
		loc := numberRE.FindAllStringIndex(text, -1)
		if len(loc) > 0 {
			last := loc[len(loc)-1]
			add(ClassNumber, last[0], last[1])
		}
	}
	return tokens
}

func firstTokenAt(text string, index int) string {
	if index < 0 || index >= len(text) {
		return ""
	}
	end := index
	for end < len(text) && !strings.ContainsRune(" \t", rune(text[end])) {
		end++
	}
	return text[index:end]
}

func extractFailure(lines []Line, folds []Fold) FailureWindow {
	stepStart, terminal := 0, len(lines)
	for i, line := range lines {
		if isTerminalError(strings.TrimSpace(StripTimestamp(line.Text))) {
			terminal = i
			break
		}
	}
	if terminal < len(lines) {
		for _, group := range folds {
			if group.StartLine > terminal {
				break
			}
			if group.Depth != 0 || group.EndLine > terminal || !strings.HasPrefix(group.Title, "Run ") ||
				!strings.HasPrefix(CommandText(lines[group.StartLine-1].Text), "##[group]") {
				continue
			}
			// The runner emits a header around the command, inputs, and
			// environment before starting the step's actual output.
			for _, line := range lines[group.StartLine:group.EndLine] {
				text := strings.TrimSpace(StripTimestamp(line.Text))
				if strings.HasPrefix(text, "shell: ") || text == "with:" || text == "env:" {
					stepStart = group.EndLine
					break
				}
			}
		}
	}
	summary := -1
	for i := stepStart; i < terminal; i++ {
		text := strings.TrimSpace(StripTimestamp(lines[i].Text))
		location := locationRE.FindStringIndex(text)
		switch {
		case codedErrorRE.MatchString(text):
			return diagnosticWindow(lines, i, terminal)
		case location != nil:
			message := strings.ToLower(text[location[1]:])
			if strings.HasPrefix(message, "error:") || strings.HasPrefix(message, "fatal error:") {
				return diagnosticWindow(lines, i, terminal)
			}
		case strings.HasPrefix(text, "error: could not compile"):
			if summary < 0 {
				summary = i
			}
		case !isWeakDiagnostic(text) && isFailureAnchor(text):
			return legacyWindow(lines, i, stepStart, terminal)
		}
	}
	if terminal == len(lines) && summary < 0 {
		return FailureWindow{}
	}
	// A warning earlier in the step can be unrelated to its failure.
	// Look for weak diagnostics among the last useful lines of output.
	tail := meaningfulTail(lines[stepStart:terminal], 8)
	for _, line := range tail {
		text := strings.TrimSpace(StripTimestamp(line.Text))
		if location := locationRE.FindStringIndex(text); location != nil {
			text = text[location[1]:]
		}
		if isWeakDiagnostic(text) {
			return diagnosticWindow(lines, line.Number-1, terminal)
		}
	}
	if summary >= 0 {
		return legacyWindow(lines, summary, stepStart, terminal)
	}
	window := append(tail[max(0, len(tail)-4):], lines[terminal])
	return failureWindow(window, window[0].Number)
}

func meaningfulTail(lines []Line, limit int) []Line {
	var tail []Line
	for i := len(lines) - 1; i >= 0 && len(tail) < limit; i-- {
		if !isExcerptNoise(lines[i].Text) {
			tail = append(tail, lines[i])
		}
	}
	slices.Reverse(tail)
	return tail
}

func legacyWindow(lines []Line, anchor, stepStart, terminal int) FailureWindow {
	start := max(stepStart, anchor-3)
	end := min(len(lines), terminal+1, anchor+6)
	// Blank context would be invisible at the start of the JSON excerpt.
	for start < anchor && strings.TrimSpace(StripTimestamp(lines[start].Text)) == "" {
		start++
	}
	return failureWindow(slices.Clone(lines[start:end]), lines[anchor].Number)
}

func diagnosticWindow(lines []Line, anchor, terminal int) FailureWindow {
	var window []Line
	for i := anchor; i < terminal && len(window) < 6; i++ {
		if !isExcerptNoise(lines[i].Text) {
			window = append(window, lines[i])
		}
	}
	if terminal < len(lines) {
		window = append(window, lines[terminal])
	}
	return failureWindow(window, lines[anchor].Number)
}

func failureWindow(lines []Line, anchor int) FailureWindow {
	return FailureWindow{
		Found:      true,
		AnchorLine: anchor,
		StartLine:  lines[0].Number,
		EndLine:    lines[len(lines)-1].Number,
		Lines:      lines,
	}
}

func isWeakDiagnostic(text string) bool {
	return strings.HasPrefix(text, "warning:") || strings.HasPrefix(text, "note:")
}

func isExcerptNoise(text string) bool {
	text = strings.TrimSpace(StripTimestamp(text))
	return text == "" || makeErrorRE.MatchString(text) ||
		strings.HasPrefix(text, "✗ shellcheck found issues") ||
		strings.HasPrefix(text, "Fix them, or suppress with an inline directive") ||
		strings.HasPrefix(text, "# shellcheck disable=") ||
		strings.HasPrefix(text, "For more information about this error, try `rustc --explain") ||
		strings.HasPrefix(text, "error: could not compile")
}

func isTerminalError(text string) bool {
	return strings.HasPrefix(text, "##[error]Process completed with exit code ") ||
		strings.HasPrefix(text, "::error::Process completed with exit code ")
}

// ClockTime extracts the zero-padded clock portion ("15:53:14.280...")
// of a line's leading runner timestamp. Lexical comparison of the
// result orders correctly, including against partial queries ("15:53").
func ClockTime(text string) (string, bool) {
	end, ok := timestampPrefixEnd(text)
	if !ok {
		return "", false
	}
	stamp := strings.TrimSuffix(text[:end], "Z")
	if t := strings.IndexByte(stamp, 'T'); t >= 0 {
		stamp = stamp[t+1:]
	}
	if len(stamp) < len("00:00:00") {
		return "", false
	}
	return stamp, true
}

// StripTimestamp removes the leading runner timestamp from a log line,
// for surfaces that want denoised excerpts.
func StripTimestamp(text string) string {
	if end, ok := timestampPrefixEnd(text); ok {
		return strings.TrimLeft(text[end:], " ")
	}
	return text
}

func isFailureAnchor(text string) bool {
	if pathRE.MatchString(text) && strings.Contains(text, " got ") && strings.Contains(text, " want ") {
		return true
	}
	return strings.Contains(text, "##[error") ||
		strings.Contains(text, "::error") ||
		strings.Contains(text, "--- FAIL:") ||
		strings.HasPrefix(text, "FAIL ") ||
		strings.Contains(strings.ToLower(text), "error:")
}

func isFailureText(text string) bool {
	return strings.Contains(text, "##[error") ||
		strings.Contains(text, "::error") ||
		strings.Contains(text, "FAIL") ||
		strings.Contains(strings.ToLower(text), "error:")
}

// Stamp is a timestamped line on a day-aware timeline: Seconds is the
// effective offset (day*86400 + clock) so gaps and ordering survive
// midnight wraps.
type Stamp struct {
	LineNumber int
	Day        int
	Clock      string
	Seconds    float64
}

// Timeline extracts the document's stamped lines with rollover-aware
// day bucketing. It is the single source for time navigation: jumps,
// gap detection, and range filtering all derive from it.
func Timeline(doc Document) []Stamp {
	var stamps []Stamp
	day := 0
	prev := ""
	for _, line := range doc.Lines {
		clock, ok := ClockTime(line.Text)
		if !ok {
			continue
		}
		if prev != "" && clock < prev {
			day++
		}
		prev = clock
		stamps = append(stamps, Stamp{
			LineNumber: line.Number,
			Day:        day,
			Clock:      clock,
			Seconds:    float64(day)*86400 + clockSeconds(clock),
		})
	}
	return stamps
}

// ClockSeconds converts "HH:MM[:SS[.fff]]" to seconds; partial inputs
// (query prefixes) are accepted. Returns false on malformed input.
func ClockSeconds(clock string) (float64, bool) {
	parts := strings.SplitN(clock, ":", 3)
	if len(parts) < 2 {
		return 0, false
	}
	total := 0.0
	multipliers := []float64{3600, 60, 1}
	for i, part := range parts {
		var value float64
		if _, err := fmt.Sscanf(part, "%f", &value); err != nil || value < 0 {
			return 0, false
		}
		total += value * multipliers[i]
	}
	return total, true
}

func clockSeconds(clock string) float64 {
	value, _ := ClockSeconds(clock)
	return value
}
