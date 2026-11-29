package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"time"
)

// ---------- Mini generatore XLSX (solo libreria standard) ----------

type Cell struct {
	V interface{} // string, int, float64, time.Time(data), Dur(minuti)
	S int         // indice stile
}

type Dur int // minuti

type Sheet struct {
	Name   string
	Rows   [][]Cell
	Widths []float64
	Freeze string // es. "B2"
	Merge  []string
}

const (
	stDefault = iota
	stHeader
	stDate
	stDur
	stWeekend
	stFestivo
	stChiusura
	stTitle
	stCenter
	stDurBold
	stBold
	stLegend
)

const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="2"><numFmt numFmtId="164" formatCode="dd/mm/yyyy"/><numFmt numFmtId="165" formatCode="[h]:mm"/></numFmts>
<fonts count="4">
<font><sz val="11"/><name val="Calibri"/></font>
<font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font>
<font><b/><sz val="14"/><color rgb="FF243B37"/><name val="Calibri"/></font>
<font><b/><sz val="11"/><name val="Calibri"/></font>
</fonts>
<fills count="7">
<fill><patternFill patternType="none"/></fill>
<fill><patternFill patternType="gray125"/></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FF348477"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFE7E9ED"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFF8D7DA"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFFFE8C2"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFE8F4F0"/><bgColor indexed="64"/></patternFill></fill>
</fills>
<borders count="2">
<border><left/><right/><top/><bottom/><diagonal/></border>
<border><left style="thin"><color rgb="FFC9CED6"/></left><right style="thin"><color rgb="FFC9CED6"/></right><top style="thin"><color rgb="FFC9CED6"/></top><bottom style="thin"><color rgb="FFC9CED6"/></bottom><diagonal/></border>
</borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="12">
<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1"/>
<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>
<xf numFmtId="164" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="165" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="0" fontId="0" fillId="3" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="0" fontId="0" fillId="4" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="0" fontId="0" fillId="5" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1"/>
<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="165" fontId="3" fillId="6" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>
<xf numFmtId="0" fontId="3" fillId="6" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/>
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func xmlEsc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func excelSerial(t time.Time) int {
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return int(d.Sub(base).Hours() / 24)
}

func sheetXML(s *Sheet) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	if s.Freeze != "" {
		// calcola colonne/righe bloccate dal riferimento
		col, row := 0, 0
		i := 0
		for i < len(s.Freeze) && s.Freeze[i] >= 'A' && s.Freeze[i] <= 'Z' {
			col = col*26 + int(s.Freeze[i]-'A'+1)
			i++
		}
		fmt.Sscanf(s.Freeze[i:], "%d", &row)
		xs, ys := col-1, row-1
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane`)
		if xs > 0 {
			fmt.Fprintf(&b, ` xSplit="%d"`, xs)
		}
		if ys > 0 {
			fmt.Fprintf(&b, ` ySplit="%d"`, ys)
		}
		pane := "bottomRight"
		if xs == 0 {
			pane = "bottomLeft"
		} else if ys == 0 {
			pane = "topRight"
		}
		fmt.Fprintf(&b, ` topLeftCell="%s" activePane="%s" state="frozen"/></sheetView></sheetViews>`, s.Freeze, pane)
	}
	if len(s.Widths) > 0 {
		b.WriteString("<cols>")
		for i, w := range s.Widths {
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, w)
		}
		b.WriteString("</cols>")
	}
	b.WriteString("<sheetData>")
	for ri, row := range s.Rows {
		fmt.Fprintf(&b, `<row r="%d">`, ri+1)
		for ci, c := range row {
			ref := fmt.Sprintf("%s%d", colName(ci), ri+1)
			switch v := c.V.(type) {
			case nil:
				if c.S != 0 {
					fmt.Fprintf(&b, `<c r="%s" s="%d"/>`, ref, c.S)
				}
			case string:
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, c.S, xmlEsc(v))
			case int:
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, c.S, v)
			case float64:
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%g</v></c>`, ref, c.S, v)
			case time.Time:
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, c.S, excelSerial(v))
			case Dur:
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%.10f</v></c>`, ref, c.S, float64(v)/1440.0)
			}
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	if len(s.Merge) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(s.Merge))
		for _, m := range s.Merge {
			fmt.Fprintf(&b, `<mergeCell ref="%s"/>`, m)
		}
		b.WriteString("</mergeCells>")
	}
	b.WriteString(`<pageMargins left="0.5" right="0.5" top="0.6" bottom="0.6" header="0.3" footer="0.3"/><pageSetup orientation="landscape" paperSize="9"/></worksheet>`)
	return b.String()
}

func writeXLSX(sheets []*Sheet) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, content string) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}
	var ct, wbSheets, wbRels strings.Builder
	ct.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>`)
	for i, s := range sheets {
		fmt.Fprintf(&ct, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i+1)
		fmt.Fprintf(&wbSheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEsc(s.Name), i+1, i+1)
		fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
	}
	ct.WriteString(`</Types>`)
	fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(sheets)+1)

	files := []struct{ n, c string }{
		{"[Content_Types].xml", ct.String()},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`},
		{"docProps/core.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:title>Report Presenze</dc:title><dc:creator>Gestione Presenze</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + `</dcterms:created></cp:coreProperties>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView/></bookViews><sheets>` + wbSheets.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + wbRels.String() + `</Relationships>`},
		{"xl/styles.xml", stylesXML},
	}
	for _, f := range files {
		if err := add(f.n, f.c); err != nil {
			return nil, err
		}
	}
	for i, s := range sheets {
		if err := add(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), sheetXML(s)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- Costruzione del report ----------

var giorni = []string{"Domenica", "Lunedì", "Martedì", "Mercoledì", "Giovedì", "Venerdì", "Sabato"}

func buildReport(from, to, userFilter string) ([]byte, error) {
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	if end.Sub(start).Hours()/24 > 400 {
		return nil, fmt.Errorf("Intervallo troppo ampio (massimo 400 giorni)")
	}
	period := fmt.Sprintf("Dal %s al %s", dateIT(from), dateIT(to))
	all := entriesInRange("", from, to)
	sheets := []*Sheet{}
	used := map[string]bool{}
	for _, u := range db.Users {
		if u.Role != "staff" || (userFilter != "" && !strings.EqualFold(u.Username, userFilter)) {
			continue
		}
		sh := &Sheet{Widths: []float64{13, 13, 16, 50}, Freeze: "A5"}
		sh.Rows = append(sh.Rows, []Cell{{"Assenze di " + u.Name, stTitle}}, []Cell{{period, stLegend}}, []Cell{},
			[]Cell{{"Data", stHeader}, {"Giorno", stHeader}, {"Tipo", stHeader}, {"Note", stHeader}})
		tot := map[string]int{}
		n := 0
		for _, e := range all {
			if e.User != u.Username || !absenceTypes[e.Type] {
				continue
			}
			d, _ := time.Parse("2006-01-02", e.Date)
			sh.Rows = append(sh.Rows, []Cell{{d, stDate}, {giorni[d.Weekday()], stDefault}, {EntryTypes[e.Type], stDefault}, {e.Note, stDefault}})
			tot[e.Type]++
			n++
		}
		if n == 0 {
			sh.Rows = append(sh.Rows, []Cell{{"Nessuna assenza nel periodo", stDefault}})
		}
		parts := []string{}
		for _, k := range []string{"ferie", "permesso", "malattia", "assenza"} {
			if tot[k] > 0 {
				parts = append(parts, fmt.Sprintf("%s: %d", EntryTypes[k], tot[k]))
			}
		}
		sh.Rows = append(sh.Rows, []Cell{}, []Cell{{"Totale giorni di assenza", stBold}, {n, stBold}, {"", stBold}, {strings.Join(parts, " · "), stBold}})
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(`[]:*?/\`, r) {
				return -1
			}
			return r
		}, u.Name)
		if len([]rune(name)) > 31 {
			name = string([]rune(name)[:31])
		}
		for used[name] {
			name += "_"
		}
		used[name] = true
		sh.Name = name
		sheets = append(sheets, sh)
	}
	if len(sheets) == 0 {
		sheets = append(sheets, &Sheet{Name: "Assenze", Rows: [][]Cell{{{"Nessun dipendente", stTitle}}}})
	}
	return writeXLSX(sheets)
}
