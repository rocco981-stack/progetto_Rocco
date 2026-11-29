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
var giorniBrevi = []string{"Do", "Lu", "Ma", "Me", "Gi", "Ve", "Sa"}
var codici = map[string]string{"presenza": "P", "smart": "P", "trasferta": "P", "ferie": "F", "malattia": "M", "permesso": "PE", "assenza": "A"}

func buildReport(from, to, userFilter string) ([]byte, error) {
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	if end.Sub(start).Hours()/24 > 400 {
		return nil, fmt.Errorf("Intervallo troppo ampio (massimo 400 giorni)")
	}
	today := time.Now().Format("2006-01-02")

	// utenti inclusi: personale amministrativo + chiunque abbia registrazioni
	all := entriesInRange("", from, to)
	has := map[string]bool{}
	for _, e := range all {
		has[e.User] = true
	}
	users := []*User{}
	for _, u := range db.Users {
		if userFilter != "" && !strings.EqualFold(u.Username, userFilter) {
			continue
		}
		if u.Role == "staff" || has[u.Username] {
			users = append(users, u)
		}
	}
	byKey := map[string]*Entry{}
	for _, e := range all {
		byKey[e.User+"|"+e.Date] = e
	}
	cal := map[string]*CalDay{}
	for _, c := range calInRange(from, to) {
		cal[c.Date] = c
	}
	days := []time.Time{}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	isWork := func(d time.Time) bool {
		wd := d.Weekday()
		return wd != time.Saturday && wd != time.Sunday && cal[d.Format("2006-01-02")] == nil
	}
	// la presenza è automatica nei giorni lavorativi senza assenze, fino a oggi
	autoPresent := func(d time.Time, e *Entry) bool {
		return e == nil && isWork(d) && d.Format("2006-01-02") <= today
	}
	expected := 0
	for _, d := range days {
		if isWork(d) {
			expected++
		}
	}
	upTo := to
	if today < upTo {
		upTo = today
	}
	period := fmt.Sprintf("Periodo: dal %s al %s", dateIT(from), dateIT(to))
	generated := "Generato il " + time.Now().Format("02/01/2006 alle 15:04")
	if upTo >= from {
		generated += " — presenze automatiche calcolate fino al " + dateIT(upTo)
	}

	// --- Foglio 1: Riepilogo
	hdr := []string{"Dipendente", "Giorni lavorativi nel periodo", "Giorni di presenza", "Ferie", "Permesso", "Malattia", "Altre assenze", "Totale giorni di assenza", "Presenze in giorni festivi o non lavorativi"}
	rie := &Sheet{Name: "Riepilogo", Widths: []float64{26, 15, 13, 9, 10, 10, 11, 13, 18}, Freeze: "B5"}
	rie.Rows = append(rie.Rows, []Cell{{"Report presenze del personale", stTitle}}, []Cell{{period, stLegend}}, []Cell{{generated, stLegend}})
	hr := []Cell{}
	for _, h := range hdr {
		hr = append(hr, Cell{h, stHeader})
	}
	rie.Rows = append(rie.Rows, hr)
	totals := make([]int, len(hdr)-1)
	for _, u := range users {
		cnt := map[string]int{}
		present, extra := 0, 0
		for _, d := range days {
			e := byKey[u.Username+"|"+d.Format("2006-01-02")]
			switch {
			case autoPresent(d, e):
				present++
			case e != nil && workTypes[e.Type]:
				present++
				if !isWork(d) {
					extra++
				}
			case e != nil:
				cnt[e.Type]++
			}
		}
		abs := cnt["ferie"] + cnt["permesso"] + cnt["malattia"] + cnt["assenza"]
		vals := []int{expected, present, cnt["ferie"], cnt["permesso"], cnt["malattia"], cnt["assenza"], abs, extra}
		row := []Cell{{u.Name, stDefault}}
		for i, v := range vals {
			row = append(row, Cell{v, stCenter})
			totals[i] += v
		}
		rie.Rows = append(rie.Rows, row)
	}
	if len(users) > 1 {
		row := []Cell{{"TOTALE", stBold}, {"", stBold}}
		for _, v := range totals[1:] {
			row = append(row, Cell{v, stBold})
		}
		rie.Rows = append(rie.Rows, row)
	}

	// --- Foglio 2: Assenze e variazioni
	det := &Sheet{Name: "Assenze", Widths: []float64{24, 12, 12, 16, 40, 28, 30}, Freeze: "A5"}
	det.Rows = append(det.Rows, []Cell{{"Assenze e variazioni registrate", stTitle}}, []Cell{{period + " — nei giorni non elencati il personale risulta presente", stLegend}}, []Cell{})
	hr = []Cell{}
	for _, h := range []string{"Dipendente", "Data", "Giorno", "Tipo", "Note", "Calendario", "Registrata il"} {
		hr = append(hr, Cell{h, stHeader})
	}
	det.Rows = append(det.Rows, hr)
	for _, u := range users {
		for _, d := range days {
			ds := d.Format("2006-01-02")
			e := byKey[u.Username+"|"+ds]
			if e == nil {
				continue
			}
			calTxt := ""
			if c := cal[ds]; c != nil {
				calTxt = strings.Title(c.Kind) + ": " + c.Desc
			}
			det.Rows = append(det.Rows, []Cell{
				{u.Name, stDefault}, {d, stDate}, {giorni[d.Weekday()], stDefault}, {EntryTypes[e.Type], stDefault},
				{e.Note, stDefault}, {calTxt, stDefault},
				{e.UpdatedAt + " (" + e.UpdatedBy + ")", stDefault},
			})
		}
	}

	// --- Foglio 3: Prospetto (griglia dipendenti x giorni)
	pro := &Sheet{Name: "Prospetto", Freeze: "B6"}
	pro.Widths = []float64{24}
	pro.Rows = append(pro.Rows,
		[]Cell{{"Prospetto presenze", stTitle}},
		[]Cell{{period + "   —   Legenda: P=Presente  F=Ferie  PE=Permesso  M=Malattia  A=Altra assenza  FEST=Festivo  CH=Chiusura", stLegend}},
		[]Cell{},
	)
	r1 := []Cell{{"Dipendente", stHeader}}
	r2 := []Cell{{"", stHeader}}
	for _, d := range days {
		pro.Widths = append(pro.Widths, 5.5)
		r1 = append(r1, Cell{d.Format("02/01"), stHeader})
		r2 = append(r2, Cell{giorniBrevi[d.Weekday()], stHeader})
	}
	pro.Widths = append(pro.Widths, 11, 11)
	r1 = append(r1, Cell{"Presenze", stHeader}, Cell{"Assenze", stHeader})
	r2 = append(r2, Cell{"", stHeader}, Cell{"", stHeader})
	pro.Rows = append(pro.Rows, r1, r2)
	for _, u := range users {
		row := []Cell{{u.Name, stDefault}}
		present, absent := 0, 0
		for _, d := range days {
			ds := d.Format("2006-01-02")
			e := byKey[u.Username+"|"+ds]
			st := stCenter
			txt := ""
			if c := cal[ds]; c != nil {
				if c.Kind == "festivo" {
					st, txt = stFestivo, "FEST"
				} else {
					st, txt = stChiusura, "CH"
				}
			} else if !isWork(d) {
				st = stWeekend
			}
			switch {
			case autoPresent(d, e):
				txt = "P"
				present++
			case e != nil && workTypes[e.Type]:
				txt = "P"
				present++
			case e != nil:
				txt = codici[e.Type]
				absent++
			}
			row = append(row, Cell{txt, st})
		}
		row = append(row, Cell{present, stCenter}, Cell{absent, stCenter})
		pro.Rows = append(pro.Rows, row)
	}

	// --- Foglio 4: Festività e chiusure
	fc := &Sheet{Name: "Festività e chiusure", Widths: []float64{13, 13, 12, 40}, Freeze: "A4"}
	fc.Rows = append(fc.Rows, []Cell{{"Festività e chiusure", stTitle}}, []Cell{{period, stLegend}})
	fc.Rows = append(fc.Rows, []Cell{{"Data", stHeader}, {"Giorno", stHeader}, {"Tipo", stHeader}, {"Descrizione", stHeader}})
	for _, d := range days {
		if c := cal[d.Format("2006-01-02")]; c != nil {
			st := stFestivo
			if c.Kind == "chiusura" {
				st = stChiusura
			}
			fc.Rows = append(fc.Rows, []Cell{{d, stDate}, {giorni[d.Weekday()], stDefault}, {strings.Title(c.Kind), st}, {c.Desc, stDefault}})
		}
	}

	return writeXLSX([]*Sheet{rie, det, pro, fc})
}
