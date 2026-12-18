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

// Cell represents a typed spreadsheet cell. When Number is non-nil, the cell
// is written as a numeric value in XLSX and formatted cleanly in CSV.
type Cell struct {
	Text   string
	Number *float64
	Header bool
}

// Sheet represents one worksheet (or the primary CSV table).
type Sheet struct {
	Name string
	Rows [][]Cell
}

func TextCell(v string) Cell {
	return Cell{Text: v}
}

func HeaderCell(v string) Cell {
	return Cell{Text: v, Header: true}
}

func NumberCell(v float64) Cell {
	n := v
	return Cell{Number: &n}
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
				record[i] = formatNumber(*cell.Number)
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
// Go standard library.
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
				w += 2.0
			} else {
				w += 1.0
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

// stylesXML defines 3 cell styles:
// 0 = default
// 1 = bold header cell with light blue tint & thin border
// 2 = wrapped body cell with thin border
const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<fonts count="2">` +
	`<font><sz val="11"/><color rgb="FF182238"/><name val="PingFang SC"/></font>` +
	`<font><b/><sz val="11"/><color rgb="FF182238"/><name val="PingFang SC"/></font>` +
	`</fonts>` +
	`<fills count="3">` +
	`<fill><patternFill patternType="none"/></fill>` +
	`<fill><patternFill patternType="gray125"/></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFEEF1FF"/><bgColor indexed="64"/></patternFill></fill>` +
	`</fills>` +
	`<borders count="2">` +
	`<border><left/><right/><top/><bottom/><diagonal/></border>` +
	`<border>` +
	`<left style="thin"><color rgb="FFD4DBE8"/></left>` +
	`<right style="thin"><color rgb="FFD4DBE8"/></right>` +
	`<top style="thin"><color rgb="FFD4DBE8"/></top>` +
	`<bottom style="thin"><color rgb="FFD4DBE8"/></bottom>` +
	`<diagonal/>` +
	`</border>` +
	`</borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="3">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>` +
	`</cellXfs>` +
	`</styleSheet>`

func buildWorksheetXML(sheet Sheet) string {
	maxCols := 0
	for _, row := range sheet.Rows {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}
	colWidths := make([]float64, maxCols)
	for i := range colWidths {
		colWidths[i] = 10
	}
	for _, row := range sheet.Rows {
		for c, cell := range row {
			var text string
			if cell.Number != nil {
				text = formatNumber(*cell.Number)
			} else {
				text = cell.Text
			}
			w := visualWidth(text) + 3
			if w > 48 {
				w = 48
			}
			if w > colWidths[c] {
				colWidths[c] = w
			}
		}
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)

	if len(sheet.Rows) > 1 && len(sheet.Rows[0]) > 0 && sheet.Rows[0][0].Header {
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
	for rIdx, row := range sheet.Rows {
		rowNum := rIdx + 1
		if len(row) == 0 {
			fmt.Fprintf(&b, `<row r="%d"/>`, rowNum)
			continue
		}
		fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for cIdx, cell := range row {
			ref := fmt.Sprintf("%s%d", colName(cIdx), rowNum)
			style := 2
			if cell.Header {
				style = 1
			}
			if cell.Number != nil && !math.IsNaN(*cell.Number) && !math.IsInf(*cell.Number, 0) {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, style, formatNumber(*cell.Number))
			} else {
				safe := sanitizeSpreadsheetText(cell.Text)
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, escapeXML(safe))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}
