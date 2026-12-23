package diagnostic

import (
	"fmt"
	"sort"
	"strings"

	"owift/internal/token"
)

// Severity distinguishes errors from warnings.
type Severity int

const (
	SeverityError Severity = iota
	SeverityWarning
)

func (s Severity) String() string {
	if s == SeverityWarning {
		return "warning"
	}
	return "error"
}

// ErrorOrigin classifies where an error came from (SPEC §5.2 4-stage classification).
type ErrorOrigin string

const (
	OriginFrontend    ErrorOrigin = ""
	OriginObjCRaw     ErrorOrigin = "[owift:objc-raw]"
	OriginFFIMismatch ErrorOrigin = "[owift:ffi-mismatch]"
	OriginInternalBug ErrorOrigin = "[owift:internal-bug]"
	OriginObjCLinker  ErrorOrigin = "[owift:objc-linker]"
)

// Diagnostic represents a single structured compiler diagnostic.
type Diagnostic struct {
	Pos      token.Pos
	Severity Severity
	Code     string
	Origin   ErrorOrigin
	Message  string
	Hint     string
	GenFile  string // optional generated .m file for OriginInternalBug
	GenLine  int
}

func (d *Diagnostic) Error() string {
	var b strings.Builder
	if d.Pos.File != "" || d.Pos.Line > 0 {
		fmt.Fprintf(&b, "%s: ", d.Pos.String())
	}
	fmt.Fprintf(&b, "%s", d.Severity.String())
	if d.Code != "" {
		fmt.Fprintf(&b, "[%s]", d.Code)
	}
	if d.Origin != OriginFrontend {
		fmt.Fprintf(&b, " %s", d.Origin)
	}
	fmt.Fprintf(&b, ": %s", d.Message)
	return b.String()
}

// Bag collects multiple diagnostics, sorts/deduplicates them, and formats caret output.
type Bag struct {
	items []*Diagnostic
}

// NewBag creates an empty diagnostic bag.
func NewBag() *Bag {
	return &Bag{}
}

// Add appends a diagnostic to the bag.
func (b *Bag) Add(d *Diagnostic) {
	if d == nil {
		return
	}
	b.items = append(b.items, d)
}

// Errorf appends a frontend error diagnostic.
func (b *Bag) Errorf(pos token.Pos, format string, args ...any) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityError,
		Origin:   OriginFrontend,
		Message:  fmt.Sprintf(format, args...),
	})
}

// ErrorWithHint appends a frontend error diagnostic with a hint line.
func (b *Bag) ErrorWithHint(pos token.Pos, msg, hint string) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityError,
		Origin:   OriginFrontend,
		Message:  msg,
		Hint:     hint,
	})
}

// Warnf appends a warning diagnostic.
func (b *Bag) Warnf(pos token.Pos, format string, args ...any) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityWarning,
		Origin:   OriginFrontend,
		Message:  fmt.Sprintf(format, args...),
	})
}

// ErrorfCode appends a frontend error diagnostic with a structured code.
func (b *Bag) ErrorfCode(code string, pos token.Pos, format string, args ...any) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityError,
		Code:     code,
		Origin:   OriginFrontend,
		Message:  fmt.Sprintf(format, args...),
	})
}

// ErrorWithHintCode appends a coded frontend error diagnostic with a hint line.
func (b *Bag) ErrorWithHintCode(code string, pos token.Pos, msg, hint string) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityError,
		Code:     code,
		Origin:   OriginFrontend,
		Message:  msg,
		Hint:     hint,
	})
}

// WarnfCode appends a coded warning diagnostic.
func (b *Bag) WarnfCode(code string, pos token.Pos, format string, args ...any) {
	b.Add(&Diagnostic{
		Pos:      pos,
		Severity: SeverityWarning,
		Code:     code,
		Origin:   OriginFrontend,
		Message:  fmt.Sprintf(format, args...),
	})
}

// HasErrors reports whether at least one SeverityError diagnostic is recorded.
func (b *Bag) HasErrors() bool {
	for _, d := range b.items {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Diagnostics returns a sorted, deduplicated copy of all diagnostics
// ordered by File -> Line -> Col -> Severity -> Message.
func (b *Bag) Diagnostics() []*Diagnostic {
	if len(b.items) == 0 {
		return nil
	}
	cp := make([]*Diagnostic, len(b.items))
	copy(cp, b.items)
	sort.SliceStable(cp, func(i, j int) bool {
		a, c := cp[i], cp[j]
		if a.Pos.File != c.Pos.File {
			return a.Pos.File < c.Pos.File
		}
		if a.Pos.Line != c.Pos.Line {
			return a.Pos.Line < c.Pos.Line
		}
		if a.Pos.Col != c.Pos.Col {
			return a.Pos.Col < c.Pos.Col
		}
		if a.Severity != c.Severity {
			return a.Severity < c.Severity
		}
		return a.Message < c.Message
	})

	dedup := make([]*Diagnostic, 0, len(cp))
	for _, d := range cp {
		if len(dedup) > 0 {
			prev := dedup[len(dedup)-1]
			if prev.Pos.File == d.Pos.File &&
				prev.Pos.Line == d.Pos.Line &&
				prev.Pos.Col == d.Pos.Col &&
				prev.Severity == d.Severity &&
				prev.Origin == d.Origin &&
				prev.Message == d.Message {
				continue
			}
		}
		dedup = append(dedup, d)
	}
	return dedup
}

type multiError struct {
	errs []error
}

func (m *multiError) Error() string {
	var b strings.Builder
	for i, err := range m.errs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(err.Error())
	}
	return b.String()
}

func (m *multiError) Unwrap() []error {
	return m.errs
}

// Err returns a joined error containing all SeverityError diagnostics, or nil.
// Uses a local multiError instead of errors.Join for Go 1.19 compatibility.
func (b *Bag) Err() error {
	diags := b.Diagnostics()
	errs := make([]error, 0, len(diags))
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	return &multiError{errs: errs}
}

// Render formats all diagnostics with source-line caret underlines (^~~~) and hints.
// sources maps file path -> full source text.
func (b *Bag) Render(sources map[string]string) string {
	diags := b.Diagnostics()
	if len(diags) == 0 {
		return ""
	}
	var out strings.Builder
	for idx, d := range diags {
		if idx > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(RenderDiagnostic(d, sources[d.Pos.File]))
	}
	return out.String()
}

// RenderDiagnostic formats a single diagnostic with its source line and ^~~~ caret.
func RenderDiagnostic(d *Diagnostic, source string) string {
	var out strings.Builder
	out.WriteString(d.Error())
	out.WriteByte('\n')

	if source != "" && d.Pos.Line > 0 {
		lines := strings.Split(source, "\n")
		if d.Pos.Line <= len(lines) {
			srcLine := strings.TrimRight(lines[d.Pos.Line-1], "\r")
			lineNumStr := fmt.Sprintf("%d", d.Pos.Line)
			pad := strings.Repeat(" ", len(lineNumStr))

			fmt.Fprintf(&out, "%s |\n", pad)
			fmt.Fprintf(&out, "%s | %s\n", lineNumStr, srcLine)

			col := d.Pos.Col
			if col < 1 {
				col = 1
			}
			caretPad := buildCaretPadding(srcLine, col-1)
			length := d.Pos.Length
			if length < 1 {
				length = 1
			}
			underline := "^"
			if length > 1 {
				underline += strings.Repeat("~", length-1)
			}
			fmt.Fprintf(&out, "%s | %s%s\n", pad, caretPad, underline)
		}
	}

	if d.Hint != "" {
		fmt.Fprintf(&out, "  hint: %s\n", d.Hint)
	}
	if d.Origin == OriginInternalBug && d.GenFile != "" {
		fmt.Fprintf(&out, "  generated: %s:%d\n", d.GenFile, d.GenLine)
	}
	return out.String()
}

func buildCaretPadding(line string, colZeroBased int) string {
	var b strings.Builder
	for i := 0; i < colZeroBased; i++ {
		if i < len(line) && line[i] == '\t' {
			b.WriteByte('\t')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}
