package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type CellAlign uint8

const (
	AlignAuto CellAlign = iota
	AlignLeft
	AlignCenter
	AlignRight
)

// Cell represents a typed spreadsheet cell. When Number is non-nil, the cell
// is written as a numeric value in XLSX and formatted cleanly in CSV.
type Cell struct {
	Text     string
	Number   *float64
	Decimals int // >0 applies fixed decimal Excel number format (1 -> 0.0, 2 -> 0.00)
	Header   bool
	Align    CellAlign
	Wrap     bool
}

// Sheet represents one worksheet (or the primary CSV table).
type Sheet struct {
	Name        string
	Rows        [][]Cell
	ColAligns   []CellAlign // Default alignment per column (also applied to headers if cell.Align == AlignAuto)
	ColMaxWidth []float64   // Optional max column width cap per column
	AutoFilter  bool
}

func TextCell(v string) Cell {
	return Cell{Text: v}
}

func WrappedTextCell(v string) Cell {
	return Cell{Text: v, Align: AlignLeft, Wrap: true}
}

func CenterTextCell(v string) Cell {
	return Cell{Text: v, Align: AlignCenter}
}

func HeaderCell(v string) Cell {
	return Cell{Text: v, Header: true}
}

func NumberCell(v float64) Cell {
	n := v
	return Cell{Number: &n}
}

func DecimalCell(v float64, decimals int) Cell {
	n := v
	return Cell{Number: &n, Decimals: decimals}
}

func IntCell(v int) Cell {
	return NumberCell(float64(v))
}

// WriteCSV serializes a single sheet as UTF-8 CSV with BOM for direct Excel
// compatibility on Windows and macOS, neutralizing spreadsheet formula prefixes.
func WriteCSV(sheet Sheet) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	for _, row := range sheet.Rows {
		record := make([]string, len(row))
		for i, cell := range row {
			if cell.Number != nil {
				record[i] = formatCSVNumber(*cell.Number, cell.Decimals)
			} else {
				record[i] = sanitizeSpreadsheetText(cell.Text)
			}
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteXLSX builds a valid multi-sheet OpenXML (.xlsx) workbook using only the
// Go standard library, with consistent horizontal/vertical alignment, crisp
// header styling, subtle alternating row fills, and auto-sized column widths.
func WriteXLSX(sheets []Sheet) ([]byte, error) {
	if len(sheets) == 0 {
		return nil, fmt.Errorf("at least one sheet is required")
	}

	normalizedNames := make([]string, len(sheets))
	usedNames := map[string]int{}
	for i, s := range sheets {
		base := sanitizeSheetName(s.Name, fmt.Sprintf("Sheet%d", i+1))
		key := strings.ToLower(base)
		if count, exists := usedNames[key]; exists {
			suffix := fmt.Sprintf("_%d", count+1)
			base = truncateRunes(base, 31-utf8.RuneCountInString(suffix)) + suffix
			usedNames[key] = count + 1
		} else {
			usedNames[key] = 1
		}
		normalizedNames[i] = base
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name string, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	if err := addFile("[Content_Types].xml", buildContentTypesXML(len(sheets))); err != nil {
		return nil, err
	}
	if err := addFile("_rels/.rels", rootRelsXML); err != nil {
		return nil, err
	}
	if err := addFile("xl/workbook.xml", buildWorkbookXML(normalizedNames)); err != nil {
		return nil, err
	}
	if err := addFile("xl/_rels/workbook.xml.rels", buildWorkbookRelsXML(len(sheets))); err != nil {
		return nil, err
	}
	if err := addFile("xl/styles.xml", stylesXML); err != nil {
		return nil, err
	}
	for i, sheet := range sheets {
		sheetXML := buildWorksheetXML(sheet)
		if err := addFile(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), sheetXML); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func formatNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatCSVNumber(v float64, decimals int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if decimals > 0 {
		return strconv.FormatFloat(v, 'f', decimals, 64)
	}
	return formatNumber(v)
}

func sanitizeSpreadsheetText(raw string) string {
	cleaned := stripInvalidXMLChars(raw)
	if cleaned == "" {
		return ""
	}
	switch cleaned[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + cleaned
	default:
		return cleaned
	}
}

func stripInvalidXMLChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0x09 || r == 0x0A || r == 0x0D ||
			(r >= 0x20 && r <= 0xD7FF) ||
			(r >= 0xE000 && r <= 0xFFFD) ||
			(r >= 0x10000 && r <= 0x10FFFF) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeSheetName(name, fallback string) string {
	replacer := strings.NewReplacer("\\", "_", "/", "_", "?", "", "*", "", "[", "(", "]", ")", ":", " ")
	cleaned := strings.TrimSpace(replacer.Replace(stripInvalidXMLChars(name)))
	cleaned = strings.Trim(cleaned, "'")
	if cleaned == "" {
		return fallback
	}
	return truncateRunes(cleaned, 31)
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func escapeXML(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func colName(idx int) string {
	n := idx + 1
	var letters []byte
	for n > 0 {
		n--
		letters = append(letters, byte('A'+(n%26)))
		n /= 26
	}
	for i, j := 0, len(letters)-1; i < j; i, j = i+1, j-1 {
		letters[i], letters[j] = letters[j], letters[i]
	}
	return string(letters)
}

func visualWidth(s string) float64 {
	best := 0.0
	for _, line := range strings.Split(s, "\n") {
		w := 0.0
		for _, r := range line {
			if r > 0x7F {
				w += 2.1
			} else {
				w += 1.05
			}
		}
		if w > best {
			best = w
		}
	}
	return best
}

func buildContentTypesXML(sheetCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	b.WriteString(`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&b, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	b.WriteString(`</Types>`)
	return b.String()
}

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
	`</Relationships>`

func buildWorkbookXML(sheetNames []string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	b.WriteString(`<sheets>`)
	for i, name := range sheetNames {
		fmt.Fprintf(&b, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escapeXML(name), i+1, i+1)
	}
	b.WriteString(`</sheets></workbook>`)
	return b.String()
}

func buildWorkbookRelsXML(sheetCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i, i)
	}
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, sheetCount+1)
	b.WriteString(`</Relationships>`)
	return b.String()
}

// Style indices in stylesXML:
//
//	0: default
//	1: header-left   (bold, #EEF1FF, horizontal=left, vertical=center, wrapText)
//	2: header-center (bold, #EEF1FF, horizontal=center, vertical=center, wrapText)
//	3: header-right  (bold, #EEF1FF, horizontal=right, vertical=center, wrapText)
//	4: body-left-white       (horizontal=left, vertical=center, indent=1, wrapText)
//	5: body-center-white     (horizontal=center, vertical=center, wrapText)
//	6: body-right-white      (horizontal=right, vertical=center, wrapText)
//	7: body-wrap-white       (horizontal=left, vertical=top, wrapText)
//	8: body-center-1dec-white (horizontal=center, vertical=center, numFmt=0.0)
//	9: body-center-2dec-white (horizontal=center, vertical=center, numFmt=0.00)
//
// 10: body-left-zebra       (#F8FAFD)
// 11: body-center-zebra     (#F8FAFD)
// 12: body-right-zebra      (#F8FAFD)
// 13: body-wrap-zebra       (#F8FAFD)
// 14: body-center-1dec-zebra (#F8FAFD, numFmt=0.0)
// 15: body-center-2dec-zebra (#F8FAFD, numFmt=0.00)
const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<numFmts count="2">` +
	`<numFmt numFmtId="164" formatCode="0.0"/>` +
	`<numFmt numFmtId="165" formatCode="0.00"/>` +
	`</numFmts>` +
	`<fonts count="2">` +
	`<font><sz val="11"/><color rgb="FF182238"/><name val="PingFang SC"/></font>` +
	`<font><b/><sz val="11"/><color rgb="FF182238"/><name val="PingFang SC"/></font>` +
	`</fonts>` +
	`<fills count="4">` +
	`<fill><patternFill patternType="none"/></fill>` +
	`<fill><patternFill patternType="gray125"/></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFEEF1FF"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFF8FAFD"/><bgColor indexed="64"/></patternFill></fill>` +
	`</fills>` +
	`<borders count="3">` +
	`<border><left/><right/><top/><bottom/><diagonal/></border>` +
	`<border>` +
	`<left style="thin"><color rgb="FFD6DEEE"/></left>` +
	`<right style="thin"><color rgb="FFD6DEEE"/></right>` +
	`<top style="thin"><color rgb="FFD6DEEE"/></top>` +
	`<bottom style="thin"><color rgb="FFB8C4E0"/></bottom>` +
	`<diagonal/>` +
	`</border>` +
	`<border>` +
	`<left style="thin"><color rgb="FFE2E7F2"/></left>` +
	`<right style="thin"><color rgb="FFE2E7F2"/></right>` +
	`<top style="thin"><color rgb="FFE2E7F2"/></top>` +
	`<bottom style="thin"><color rgb="FFE2E7F2"/></bottom>` +
	`<diagonal/>` +
	`</border>` +
	`</borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="16">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
	// 1..3 Headers
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="center" indent="1" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center" wrapText="1"/></xf>` +
	// 4..9 Body white rows
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="2" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="center" indent="1" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="2" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="2" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="2" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="top" wrapText="1"/></xf>` +
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="2" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` +
	`<xf numFmtId="165" fontId="0" fillId="0" borderId="2" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` +
	// 10..15 Body zebra rows
	`<xf numFmtId="0" fontId="0" fillId="3" borderId="2" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="center" indent="1" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="3" borderId="2" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="3" borderId="2" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="3" borderId="2" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="top" wrapText="1"/></xf>` +
	`<xf numFmtId="164" fontId="0" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` +
	`<xf numFmtId="165" fontId="0" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` +
	`</cellXfs>` +
	`</styleSheet>`

func resolveCellAlign(cell Cell, colIdx int, colAligns []CellAlign) CellAlign {
	if cell.Align != AlignAuto {
		return cell.Align
	}
	if colIdx < len(colAligns) && colAligns[colIdx] != AlignAuto {
		return colAligns[colIdx]
	}
	if cell.Number != nil {
		return AlignCenter
	}
	return AlignLeft
}

func resolveStyleIndex(cell Cell, align CellAlign, zebra bool) int {
	if cell.Header {
		switch align {
		case AlignCenter:
			return 2
		case AlignRight:
			return 3
		default:
			return 1
		}
	}
	offset := 0
	if zebra {
		offset = 6
	}
	if cell.Number != nil {
		if cell.Decimals == 1 {
			return 8 + offset
		}
		if cell.Decimals >= 2 {
			return 9 + offset
		}
	}
	if cell.Wrap {
		return 7 + offset
	}
	switch align {
	case AlignCenter:
		return 5 + offset
	case AlignRight:
		return 6 + offset
	default:
		return 4 + offset
	}
}

func estimateWrappedLines(text string, colWidth float64) int {
	if text == "" {
		return 1
	}
	effectiveWidth := math.Max(10, colWidth-3)
	lines := 0
	for _, seg := range strings.Split(text, "\n") {
		w := visualWidth(seg)
		if w <= effectiveWidth {
			lines++
		} else {
			lines += int(math.Ceil(w / effectiveWidth))
		}
	}
	if lines < 1 {
		return 1
	}
	return lines
}

func buildWorksheetXML(sheet Sheet) string {
	maxCols := 0
	for _, row := range sheet.Rows {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}
	colWidths := make([]float64, maxCols)
	for i := range colWidths {
		colWidths[i] = 11
	}
	for _, row := range sheet.Rows {
		for c, cell := range row {
			var text string
			if cell.Number != nil {
				text = formatCSVNumber(*cell.Number, cell.Decimals)
			} else {
				text = cell.Text
			}
			w := visualWidth(text) + 5
			maxW := 40.0
			if c < len(sheet.ColMaxWidth) && sheet.ColMaxWidth[c] > 0 {
				maxW = sheet.ColMaxWidth[c]
			}
			if w > maxW {
				w = maxW
			}
			if w > colWidths[c] {
				colWidths[c] = w
			}
		}
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)

	hasHeader := len(sheet.Rows) > 1 && len(sheet.Rows[0]) > 0 && sheet.Rows[0][0].Header
	if hasHeader {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	}
	if maxCols > 0 {
		b.WriteString(`<cols>`)
		for i, width := range colWidths {
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, width)
		}
		b.WriteString(`</cols>`)
	}

	b.WriteString(`<sheetData>`)
	bodySeq := 0
	for rIdx, row := range sheet.Rows {
		rowNum := rIdx + 1
		if len(row) == 0 {
			fmt.Fprintf(&b, `<row r="%d" ht="14" customHeight="1"/>`, rowNum)
			bodySeq = 0
			continue
		}
		isHeaderRow := row[0].Header
		if isHeaderRow {
			bodySeq = 0
		} else {
			bodySeq++
		}
		zebra := !isHeaderRow && bodySeq%2 == 0

		// Compute comfortable row height accounting for wrapped headers or long feedback.
		maxLines := 1
		for cIdx, cell := range row {
			if cell.Number == nil && (cell.Header || cell.Wrap) {
				lines := estimateWrappedLines(cell.Text, colWidths[cIdx])
				if lines > maxLines {
					maxLines = lines
				}
			}
		}
		if maxLines > 6 {
			maxLines = 6
		}
		rowHeight := 24.0
		if isHeaderRow {
			rowHeight = math.Max(28, float64(maxLines)*18+10)
		} else if maxLines > 1 {
			rowHeight = math.Max(24, float64(maxLines)*16+8)
		}

		fmt.Fprintf(&b, `<row r="%d" ht="%.1f" customHeight="1">`, rowNum, rowHeight)
		for cIdx, cell := range row {
			ref := fmt.Sprintf("%s%d", colName(cIdx), rowNum)
			align := resolveCellAlign(cell, cIdx, sheet.ColAligns)
			style := resolveStyleIndex(cell, align, zebra)
			if cell.Number != nil && !math.IsNaN(*cell.Number) && !math.IsInf(*cell.Number, 0) {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, style, formatNumber(*cell.Number))
			} else {
				safe := sanitizeSpreadsheetText(cell.Text)
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, escapeXML(safe))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)

	if sheet.AutoFilter && hasHeader && maxCols > 0 {
		fmt.Fprintf(&b, `<autoFilter ref="A1:%s%d"/>`, colName(maxCols-1), len(sheet.Rows))
	}

	b.WriteString(`</worksheet>`)
	return b.String()
}
