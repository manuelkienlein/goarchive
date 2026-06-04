package modernize

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	docx2pdf "github.com/bobyeoh/docx2pdf-go"
	"github.com/go-richdoc/richdoc"
)

type richTextStyle struct {
	bold       bool
	italic     bool
	strike     bool
	monospace  bool
	fontSize   float64
	linkURL    string
	linkAnchor string
}

func renderRichDocumentPDF(ctx context.Context, source *richdoc.Document, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body := richBlocksToPDF(ctx, source.Blocks, 0)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(body) == 0 {
		body = []docx2pdf.Block{docx2pdf.Paragraph{OutlineLvl: -1}}
	}
	document := &docx2pdf.Document{
		Body:     body,
		PageSize: docx2pdf.A4Twips,
		Margins:  docx2pdf.DefaultMarginsTwips,
	}
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("open PDF output: %w", err)
	}
	renderErr := docx2pdf.RenderWriter(document, contextWriter{ctx: ctx, writer: output}, docx2pdf.Options{})
	closeErr := output.Close()
	if renderErr != nil {
		return renderErr
	}
	if closeErr != nil {
		return fmt.Errorf("close PDF output: %w", closeErr)
	}
	return ctx.Err()
}

func richBlocksToPDF(ctx context.Context, blocks []richdoc.Block, indent float64) []docx2pdf.Block {
	result := make([]docx2pdf.Block, 0, len(blocks))
	for _, block := range blocks {
		if ctx.Err() != nil {
			return result
		}
		switch value := block.(type) {
		case richdoc.Heading:
			level := value.Level
			if level < 1 {
				level = 1
			}
			if level > 6 {
				level = 6
			}
			style := richTextStyle{bold: true, fontSize: 24 - float64(level-1)*2}
			runs := richInlinesToPDF(value.Inlines, style)
			if value.ID != "" {
				runs = applyBookmark(runs, value.ID)
			}
			result = append(result, docx2pdf.Paragraph{
				Runs:          runs,
				IndentLeftPt:  indent,
				SpacingBefore: 12,
				SpacingAfter:  6,
				KeepNext:      true,
				OutlineLvl:    level - 1,
			})
		case richdoc.Paragraph:
			result = append(result, docx2pdf.Paragraph{
				Runs:         richInlinesToPDF(value.Inlines, richTextStyle{}),
				IndentLeftPt: indent,
				SpacingAfter: 6,
				OutlineLvl:   -1,
			})
		case richdoc.List:
			result = append(result, richListToPDF(ctx, value, indent)...)
		case richdoc.CodeBlock:
			result = append(result, docx2pdf.Paragraph{
				Runs:         textWithBreaks(value.Text, richTextStyle{monospace: true}),
				IndentLeftPt: indent + 18,
				SpacingAfter: 6,
				OutlineLvl:   -1,
			})
		case richdoc.BlockQuote:
			result = append(result, richBlocksToPDF(ctx, value.Blocks, indent+36)...)
		case richdoc.Table:
			result = append(result, richTableToPDF(value))
		case richdoc.ThematicBreak:
			result = append(result, docx2pdf.Paragraph{
				Runs:         []docx2pdf.Run{{HorizontalRule: true}},
				IndentLeftPt: indent,
				SpacingAfter: 6,
				OutlineLvl:   -1,
			})
		case richdoc.MathBlock:
			result = append(result, docx2pdf.Paragraph{
				Runs:         textWithBreaks(value.TeX, richTextStyle{monospace: true}),
				IndentLeftPt: indent,
				SpacingAfter: 6,
				OutlineLvl:   -1,
			})
		case richdoc.RawBlock:
			// Format-specific data cannot be rendered safely into PDF. It remains
			// represented in the source and is covered by the manual-review flag.
		}
	}
	return result
}

func richListToPDF(ctx context.Context, list richdoc.List, indent float64) []docx2pdf.Block {
	result := make([]docx2pdf.Block, 0, len(list.Items))
	number := list.Start
	if number < 1 {
		number = 1
	}
	for index, item := range list.Items {
		prefix := "• "
		if list.Ordered {
			prefix = strconv.Itoa(number+index) + ". "
		}
		itemBlocks := richBlocksToPDF(ctx, item.Blocks, indent+18)
		if len(itemBlocks) == 0 {
			result = append(result, docx2pdf.Paragraph{
				Runs:         []docx2pdf.Run{{Text: prefix}},
				IndentLeftPt: indent + 18,
				SpacingAfter: 3,
				OutlineLvl:   -1,
			})
			continue
		}
		if paragraph, ok := itemBlocks[0].(docx2pdf.Paragraph); ok {
			paragraph.Runs = append([]docx2pdf.Run{{Text: prefix}}, paragraph.Runs...)
			paragraph.SpacingAfter = 3
			itemBlocks[0] = paragraph
		} else {
			itemBlocks = append([]docx2pdf.Block{docx2pdf.Paragraph{
				Runs:         []docx2pdf.Run{{Text: prefix}},
				IndentLeftPt: indent + 18,
				SpacingAfter: 3,
				OutlineLvl:   -1,
			}}, itemBlocks...)
		}
		result = append(result, itemBlocks...)
	}
	return result
}

func richTableToPDF(table richdoc.Table) docx2pdf.Table {
	rows := make([]docx2pdf.TableRow, 0, len(table.Rows)+1)
	if len(table.Header) > 0 {
		rows = append(rows, richTableRowToPDF(table.Header, true))
	}
	for _, row := range table.Rows {
		rows = append(rows, richTableRowToPDF(row, false))
	}
	return docx2pdf.Table{Rows: rows, Layout: "auto"}
}

func richTableRowToPDF(cells []richdoc.Cell, header bool) docx2pdf.TableRow {
	result := docx2pdf.TableRow{Cells: make([]docx2pdf.TableCell, 0, len(cells)), IsHeader: header}
	for _, cell := range cells {
		style := richTextStyle{bold: header}
		result.Cells = append(result.Cells, docx2pdf.TableCell{
			Blocks:   []docx2pdf.Block{docx2pdf.Paragraph{Runs: richInlinesToPDF(cell.Inlines, style), OutlineLvl: -1}},
			GridSpan: 1,
		})
	}
	return result
}

func richInlinesToPDF(inlines []richdoc.Inline, style richTextStyle) []docx2pdf.Run {
	var result []docx2pdf.Run
	for _, inline := range inlines {
		switch value := inline.(type) {
		case richdoc.Text:
			result = appendStyledText(result, value.Value, style)
		case richdoc.Emph:
			nested := style
			nested.italic = true
			result = append(result, richInlinesToPDF(value.Inlines, nested)...)
		case richdoc.Strong:
			nested := style
			nested.bold = true
			result = append(result, richInlinesToPDF(value.Inlines, nested)...)
		case richdoc.Strikethrough:
			nested := style
			nested.strike = true
			result = append(result, richInlinesToPDF(value.Inlines, nested)...)
		case richdoc.Code:
			nested := style
			nested.monospace = true
			result = appendStyledText(result, value.Value, nested)
		case richdoc.Link:
			nested := style
			nested.linkURL = value.URL
			result = append(result, richInlinesToPDF(value.Inlines, nested)...)
		case richdoc.Image:
			alternative := strings.TrimSpace(value.Alt)
			if alternative == "" {
				alternative = "image omitted"
			}
			result = appendStyledText(result, "["+alternative+"]", style)
		case richdoc.Math:
			nested := style
			nested.monospace = true
			result = appendStyledText(result, value.TeX, nested)
		case richdoc.LineBreak:
			result = append(result, docx2pdf.Run{IsBreak: true})
		case richdoc.Footnote:
			text := strings.TrimSpace(richdoc.PlainText(&richdoc.Document{Blocks: value.Blocks}))
			if text != "" {
				footnoteStyle := style
				footnoteStyle.fontSize = 8
				result = appendStyledText(result, " ["+text+"]", footnoteStyle)
			}
		case richdoc.Anchor:
			nested := style
			anchored := richInlinesToPDF(value.Inlines, nested)
			result = append(result, applyBookmark(anchored, value.ID)...)
		case richdoc.CrossRef:
			nested := style
			nested.linkAnchor = value.Target
			if len(value.Inlines) > 0 {
				result = append(result, richInlinesToPDF(value.Inlines, nested)...)
			} else {
				result = appendStyledText(result, value.Target, nested)
			}
		case richdoc.RawInline:
			// See RawBlock above: raw source syntax is intentionally not printed.
		}
	}
	return result
}

func appendStyledText(result []docx2pdf.Run, text string, style richTextStyle) []docx2pdf.Run {
	if text == "" {
		return result
	}
	props := docx2pdf.RunProps{
		Bold:     style.bold,
		Italic:   style.italic,
		Strike:   style.strike,
		FontSize: style.fontSize,
	}
	if style.monospace {
		props.FontFamily = "Courier New"
	}
	if style.linkURL != "" || style.linkAnchor != "" {
		props.Underline = true
		props.Color = "0563C1"
	}
	return append(result, docx2pdf.Run{
		Text:       text,
		LinkURL:    style.linkURL,
		LinkAnchor: style.linkAnchor,
		Props:      props,
	})
}

func textWithBreaks(text string, style richTextStyle) []docx2pdf.Run {
	lines := strings.Split(text, "\n")
	var result []docx2pdf.Run
	for index, line := range lines {
		if index > 0 {
			result = append(result, docx2pdf.Run{IsBreak: true})
		}
		result = appendStyledText(result, line, style)
	}
	return result
}

func applyBookmark(runs []docx2pdf.Run, bookmark string) []docx2pdf.Run {
	if bookmark == "" {
		return runs
	}
	if len(runs) == 0 {
		return []docx2pdf.Run{{Bookmark: bookmark}}
	}
	runs[0].Bookmark = bookmark
	return runs
}
