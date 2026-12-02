// Package chain sprawdza cały łańcuch wzorów DOCX → godocxgo → Markdown z LaTeX-em → gomdgo z gomathgo →
// HTML z MathML → gopdfgo z gomathgo → PDF (ADR 0060). Moduł jest osobny, żeby główny moduł gopdfgo nie zależał
// od godocxgo i gomdgo.
package chain

import (
	"archive/zip"
	"bytes"
	"strings"
	"time"
)

// Wzory wsadu formulas.docx w zapisie Office Math (ECMA-376 część 1, § 22.1), pisanym ręcznie według normy.
// Każdy sprawdza inną konstrukcję; tekst wokół ma polskie znaki.
var displayFormulas = []string{
	// ułamek, pierwiastek, plus-minus, potęga
	`<m:r><m:t>x=</m:t></m:r><m:f><m:num><m:r><m:t>−b±</m:t></m:r><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:sSup><m:e><m:r><m:t>b</m:t></m:r></m:e><m:sup><m:r><m:t>2</m:t></m:r></m:sup></m:sSup><m:r><m:t>−4ac</m:t></m:r></m:e></m:rad></m:num><m:den><m:r><m:t>2a</m:t></m:r></m:den></m:f>`,
	// suma z granicami
	`<m:nary><m:naryPr><m:chr m:val="∑"/></m:naryPr><m:sub><m:r><m:t>k=1</m:t></m:r></m:sub><m:sup><m:r><m:t>n</m:t></m:r></m:sup><m:e><m:r><m:t>k</m:t></m:r></m:e></m:nary><m:r><m:t>=</m:t></m:r><m:f><m:num><m:r><m:t>n</m:t></m:r><m:d><m:e><m:r><m:t>n+1</m:t></m:r></m:e></m:d></m:num><m:den><m:r><m:t>2</m:t></m:r></m:den></m:f>`,
	// całka, indeks górny złożony
	`<m:nary><m:naryPr><m:chr m:val="∫"/></m:naryPr><m:sub><m:r><m:t>0</m:t></m:r></m:sub><m:sup><m:r><m:t>∞</m:t></m:r></m:sup><m:e><m:sSup><m:e><m:r><m:t>e</m:t></m:r></m:e><m:sup><m:r><m:t>−</m:t></m:r><m:sSup><m:e><m:r><m:t>x</m:t></m:r></m:e><m:sup><m:r><m:t>2</m:t></m:r></m:sup></m:sSup></m:sup></m:sSup><m:r><m:t>dx</m:t></m:r></m:e></m:nary><m:r><m:t>=</m:t></m:r><m:f><m:num><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:r><m:t>π</m:t></m:r></m:e></m:rad></m:num><m:den><m:r><m:t>2</m:t></m:r></m:den></m:f>`,
	// macierz w nawiasach
	`<m:r><m:t>A=</m:t></m:r><m:d><m:e><m:m><m:mr><m:e><m:r><m:t>a</m:t></m:r></m:e><m:e><m:r><m:t>b</m:t></m:r></m:e></m:mr><m:mr><m:e><m:r><m:t>c</m:t></m:r></m:e><m:e><m:r><m:t>d</m:t></m:r></m:e></m:mr></m:m></m:e></m:d>`,
	// symbol Newtona (ułamek bez kreski)
	`<m:sSup><m:e><m:d><m:e><m:r><m:t>x+a</m:t></m:r></m:e></m:d></m:e><m:sup><m:r><m:t>n</m:t></m:r></m:sup></m:sSup><m:r><m:t>=</m:t></m:r><m:nary><m:naryPr><m:chr m:val="∑"/></m:naryPr><m:sub><m:r><m:t>k=0</m:t></m:r></m:sub><m:sup><m:r><m:t>n</m:t></m:r></m:sup><m:e><m:d><m:e><m:f><m:fPr><m:type m:val="noBar"/></m:fPr><m:num><m:r><m:t>n</m:t></m:r></m:num><m:den><m:r><m:t>k</m:t></m:r></m:den></m:f></m:e></m:d><m:sSup><m:e><m:r><m:t>x</m:t></m:r></m:e><m:sup><m:r><m:t>k</m:t></m:r></m:sup></m:sSup><m:sSup><m:e><m:r><m:t>a</m:t></m:r></m:e><m:sup><m:r><m:t>n−k</m:t></m:r></m:sup></m:sSup></m:e></m:nary>`,
	// granica, funkcja
	`<m:func><m:fName><m:limLow><m:e><m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>lim</m:t></m:r></m:e><m:lim><m:r><m:t>x→0</m:t></m:r></m:lim></m:limLow></m:fName><m:e><m:f><m:num><m:func><m:fName><m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>sin</m:t></m:r></m:fName><m:e><m:r><m:t>x</m:t></m:r></m:e></m:func></m:num><m:den><m:r><m:t>x</m:t></m:r></m:den></m:f></m:e></m:func><m:r><m:t>=1</m:t></m:r>`,
	// pierwiastek stopnia trzeciego, indeks dolny i górny, kreska nad
	`<m:rad><m:deg><m:r><m:t>3</m:t></m:r></m:deg><m:e><m:r><m:t>x</m:t></m:r></m:e></m:rad><m:r><m:t>+</m:t></m:r><m:sSubSup><m:e><m:r><m:t>x</m:t></m:r></m:e><m:sub><m:r><m:t>i</m:t></m:r></m:sub><m:sup><m:r><m:t>2</m:t></m:r></m:sup></m:sSubSup><m:r><m:t>+</m:t></m:r><m:bar><m:barPr><m:pos m:val="top"/></m:barPr><m:e><m:r><m:t>y</m:t></m:r></m:e></m:bar>`,
	// odstępy w tekście wzoru (jak w plikach Worda: „…,  −∞<x<∞”)
	`<m:sSup><m:e><m:r><m:t>e</m:t></m:r></m:e><m:sup><m:r><m:t>x</m:t></m:r></m:sup></m:sSup><m:r><m:t xml:space="preserve">=1+x+…,  −∞&lt;x&lt;∞</m:t></m:r>`,
}

// inlineFormula stoi w akapicie tekstu.
const inlineFormula = `<m:r><m:t>E=m</m:t></m:r><m:sSup><m:e><m:r><m:t>c</m:t></m:r></m:e><m:sup><m:r><m:t>2</m:t></m:r></m:sup></m:sSup>`

// FormulaCount: liczba wzorów we wsadzie formulas.docx.
var FormulaCount = len(displayFormulas) + 1

// FormulasDOCX buduje wsad formulas.docx: najmniejszy pakiet WordprocessingML (typy treści, relacja do
// dokumentu, dokument), stała data w archiwum, więc te same bajty przy każdym wywołaniu.
func FormulasDOCX() []byte {
	var body strings.Builder
	para := func(inner string) { body.WriteString("<w:p>" + inner + "</w:p>") }
	text := func(s string) string { return `<w:r><w:t xml:space="preserve">` + s + `</w:t></w:r>` }
	para(text("Wzory Office Math do próby całego łańcucha gopdfgo."))
	para(text("Wzór w wierszu: ") + "<m:oMath>" + inlineFormula + "</m:oMath>" + text(" — zależność masy i energii."))
	for _, f := range displayFormulas {
		para("<m:oMathPara><m:oMath>" + f + "</m:oMath></m:oMathPara>")
	}
	para(text("Koniec próby: żółć, gęś, źdźbło."))

	parts := []struct{ name, data string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"><w:body>` + body.String() + `</w:body></w:document>`},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	stamp := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	for _, p := range parts {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			panic(err)
		}
		w.Write([]byte(p.data))
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
