package compare

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"strconv"
	"strings"

	comparelocalization "github.com/zc310/ofd/internal/localization/compare"
)

//go:embed templates/text.html
var plainTextHTML string

//go:embed templates/text.css
var plainTextCSS string

//go:embed templates/text.js
var plainTextJS string

func validatePlainTextReport(report *Report) error {
	for _, input := range report.Inputs {
		if input.Text == nil {
			return fmt.Errorf("%w: 报告缺少文本来源", errTextInput)
		}
	}
	before := report.Inputs[report.Baseline-1].Text.ReviewLines()
	for _, comparison := range report.Comparisons {
		if comparison.Text == nil {
			return fmt.Errorf("%w: 报告缺少全文差异", errTextInput)
		}
		after := report.Inputs[comparison.Target-1].Text.ReviewLines()
		for _, block := range comparison.Text.Blocks {
			for _, row := range block.Rows {
				if row.Before < 0 || row.Before > len(before) || row.After < 0 || row.After > len(after) ||
					(row.Before == 0 && row.After == 0) || (block.Equal && (row.Before == 0 || row.After == 0)) {
					return fmt.Errorf("%w: 报告的来源行号无效", errTextInput)
				}
			}
		}
	}
	return nil
}

func (v reportView) textLocation(input Input, number int) string {
	if number == 0 {
		return ""
	}
	location := input.Text.Location(number)
	if len(location.Pages) > 0 {
		return comparelocalization.Text(v.localizer.Language(), "sourcePages", "pages", textPageNumbers(location.Pages))
	}
	if location.FirstLine != location.LastLine {
		return fmt.Sprintf("%d–%d", location.FirstLine, location.LastLine)
	}
	return strconv.Itoa(location.FirstLine)
}

func textPageNumbers(pages []int) string {
	values := make([]string, len(pages))
	for i, page := range pages {
		values[i] = strconv.Itoa(page)
	}
	return strings.Join(values, ",")
}

func (v reportView) textNote() string {
	id := "plainTextNote"
	if v.report.Text.Mode == "content" {
		id = "textContentNote"
	} else if v.report.Text.DocumentInput > 0 {
		id = "textDocumentStrictNote"
	}
	return comparelocalization.Text(v.localizer.Language(), id)
}

func textSourceContent(source *TextSource) string {
	var b strings.Builder
	if source != nil {
		for _, line := range source.Lines {
			b.WriteString(line.Text)
		}
	}
	return b.String()
}

func (v reportView) writePlainTextHTML(w io.Writer) error {
	message := func(id string, args ...any) string {
		return comparelocalization.Text(v.localizer.Language(), id, args...)
	}
	t, err := template.New("text").Funcs(template.FuncMap{
		"msg":       message,
		"generator": v.htmlGenerator,
		"language":  func() string { return v.localizer.Language() },
		"style":     func() template.CSS { return template.CSS(plainTextCSS) },
		"script":    func() template.JS { return template.JS(plainTextJS) },
		"content":   textSourceContent,
		"encodingLabel": func(input Input) string {
			if input.Format != "txt" {
				return strings.ToUpper(input.Format)
			}
			return input.Text.Encoding
		},
		"note":        v.textNote,
		"location":    v.textLocation,
		"pageNumbers": textPageNumbers,
		"line": func(input Input, number int) string {
			if input.Text == nil || number < 1 || number > len(input.Text.ReviewLines()) {
				return ""
			}
			return input.Text.ReviewLines()[number-1].Text
		},
		"display": func(text string) string { return strings.ReplaceAll(text, "\n", "↵") },
		"input":   func(number int) Input { return v.report.Inputs[number-1] },
	}).Parse(plainTextHTML)
	if err != nil {
		return err
	}
	return t.Execute(w, v.report)
}

func (v reportView) writePlainText(w io.Writer) error {
	output := &reportTextWriter{w: w}
	b := reportTextWriter{w: output}
	message := func(id string, args ...any) string {
		return comparelocalization.Text(v.localizer.Language(), id, args...)
	}
	if v.markdown {
		fmt.Fprintf(output, "# %s\n\n<pre>", message("textReportTitle"))
		b.w = escapedReportWriter{output}
	} else {
		fmt.Fprintln(&b, message("textReportTitle"))
	}
	fmt.Fprintln(&b, v.textNote())
	if settings := v.report.Text; settings.DocumentInput > 0 {
		scope := settings.DocumentPages
		if scope == "" {
			scope = message("allPages")
		}
		fmt.Fprintln(&b, message("textDocumentScope", "pages", scope))
		fmt.Fprintln(&b, message("textDocumentScopeNote"))
		if len(settings.EmptyPages) > 0 {
			fmt.Fprintln(&b, message("textEmptyPages", "pages", textPageNumbers(settings.EmptyPages)))
		}
		if v.report.PDF != nil {
			fmt.Fprintf(&b, "PDF: %s\n", v.report.PDF.Backend)
		}
	}
	for _, input := range v.report.Inputs {
		fmt.Fprintf(&b, "%s · %s · SHA-256 %s\n", input.Name, input.Text.Encoding, input.SHA256)
	}
	for _, comparison := range v.report.Comparisons {
		verdict := "textsEqual"
		if !comparison.Equal {
			verdict = "textsDifferent"
		}
		fmt.Fprintln(&b, message(verdict))
		fmt.Fprintln(&b, message("textChangesCount", "count", comparison.Text.Changes))
		if comparison.Text.Coarse {
			fmt.Fprintln(&b, message("textCoarse"))
		}
		before, after := v.report.Inputs[v.report.Baseline-1], v.report.Inputs[comparison.Target-1]
		for _, block := range comparison.Text.Blocks {
			for _, row := range block.Rows {
				if block.Equal {
					fmt.Fprintf(&b, "  %s → %s: %s\n", v.textLocation(before, row.Before), v.textLocation(after, row.After),
						strings.ReplaceAll(before.Text.ReviewLines()[row.Before-1].Text, "\n", "↵"))
					continue
				}
				if row.Before > 0 {
					fmt.Fprintf(&b, "- %s: %s\n", v.textLocation(before, row.Before), strings.ReplaceAll(before.Text.ReviewLines()[row.Before-1].Text, "\n", "↵"))
				}
				if row.After > 0 {
					fmt.Fprintf(&b, "+ %s: %s\n", v.textLocation(after, row.After), strings.ReplaceAll(after.Text.ReviewLines()[row.After-1].Text, "\n", "↵"))
				}
			}
		}
	}
	if v.markdown {
		fmt.Fprintln(output, "</pre>")
	}
	return output.err
}
