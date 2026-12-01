package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf16"

	cs "github.com/polestorm/gopdfgo/internal/pdflib/contentstream"
	pdfFonts "github.com/polestorm/gopdfgo/internal/pdflib/fonts"
	"github.com/polestorm/gopdfgo/internal/pdflib/model"
)

// Niewidoczna warstwa tekstu złożonych wzorów MathML (gopdfgo, ADR 0059). Wzór jest rysowany konturami,
// więc nie ma tekstu do zaznaczenia, kopiowania i wyszukiwania. Pod nim stoją niewidoczne znaki (tryb 3,
// ISO 32000-1 § 9.3.6) czcionki Type 3, której każdy kod ma w ToUnicode jeden znak zapisu liniowego
// wzoru, a całość leży w treści oznaczonej /Span z /ActualText (§ 14.9.4).
//
// Obie warstwy są potrzebne: poppler i Acrobat czytają /ActualText, ale tylko gdy w ciągu jest choć jeden
// znak tekstu; Podgląd macOS (PDFKit, sprawdzone 2026-12-01) przyjmuje /ActualText tylko jednoznakowy,
// a pdf.js go pomija, więc oba czytają znaki z ToUnicode.

// DrawWithActualText (backend.ActualTextDrawer) rysuje draw, a pod nim tekst text w rozmiarze size na
// linii bazowej baseline, rozłożony równo na szerokości width od x. W PDF z tagami ciąg leży wewnątrz
// treści znacznika Formula.
func (g *group) DrawWithActualText(text string, x, baseline, width, size fl, draw func()) {
	runes := []rune(textLayerString(text))
	g.holdMarked(func() {
		g.stream.Ops(cs.OpBeginMarkedContent{
			Tag:        "Span",
			Properties: cs.PropertyListDict{"ActualText": model.ObjStringLiteral(contentTextString(string(runes)))},
		})
		draw()
		if width > 0 && size > 0 && len(runes) > 0 {
			g.stream.SaveState()
			g.stream.BeginText()
			g.stream.Ops(cs.OpSetTextRender{Render: 3})
			// oś y strony biegnie w dół, stąd -size
			g.stream.SetTextMatrix(width/fl(len(runes)), 0, 0, -size, x, baseline)
			var run []byte
			current := -1
			flush := func() {
				if len(run) > 0 {
					g.stream.Ops(cs.OpShowText{Text: string(run)})
					run = run[:0]
				}
			}
			for _, r := range runes {
				c := g.cache.invisible.code(r)
				if c.font != current {
					flush()
					g.stream.SetFontAndSize(pdfFonts.BuiltFont{Meta: g.cache.invisible.fonts[c.font].dict}, 1)
					current = c.font
				}
				run = append(run, c.code)
			}
			flush()
			g.stream.EndText()
			g.stream.RestoreState()
		}
		g.stream.Ops(cs.OpEndMarkedContent{})
	})
}

// textLayerString usuwa znaki, których ToUnicode i napis tekstowy PDF nie powinny zawierać: sterujące
// oraz U+FEFF, U+FFFE i U+FFFF (ISO 19005-2 § 6.2.11.7.2 zabrania wartości 0, U+FEFF i U+FFFE).
func textLayerString(text string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7F && r <= 0x9F || r == 0xFEFF || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, text)
}

// contentTextString koduje napis tekstowy PDF (ISO 32000-1 § 7.9.2.2) do zapisu w strumieniu treści,
// gdzie napisy nie przechodzą przez kodowanie pliku: ASCII bez zmian, inaczej UTF-16BE ze znacznikiem
// kolejności bajtów.
func contentTextString(text string) string {
	ascii := true
	for i := 0; i < len(text); i++ {
		if text[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return text
	}
	out := []byte{0xFE, 0xFF}
	for _, u := range utf16.Encode([]rune(text)) {
		out = append(out, byte(u>>8), byte(u))
	}
	return string(out)
}

// invisibleFonts przydziela znakom kody w czcionkach Type 3 niewidocznej warstwy: kolejno, w kolejności
// rysowania (więc bajty pliku są powtarzalne), po 254 znaki na czcionkę (kody 1–255 bez 32, który
// czytniki traktują jako odstęp między słowami, § 9.3.3).
type invisibleFonts struct {
	codes map[rune]invisibleCode
	fonts []*invisibleFont
}

type invisibleCode struct {
	font int
	code byte
}

type invisibleFont struct {
	dict  *model.FontDict
	runes map[byte]rune
	next  int // następny wolny kod
	index int // numer czcionki w dokumencie (nazwa w FontDescriptor)
}

func (f *invisibleFonts) code(r rune) invisibleCode {
	if c, ok := f.codes[r]; ok {
		return c
	}
	if len(f.fonts) == 0 || f.fonts[len(f.fonts)-1].next > 255 {
		f.fonts = append(f.fonts, newInvisibleFont(len(f.fonts)))
	}
	font := f.fonts[len(f.fonts)-1]
	c := invisibleCode{font: len(f.fonts) - 1, code: byte(font.next)}
	font.runes[c.code] = r
	font.next++
	if font.next == 32 {
		font.next++
	}
	font.dict.Subtype = invisibleType3(font.index, int(c.code))
	font.dict.ToUnicode = &model.UnicodeCMap{Stream: newStream(invisibleCMap(font.runes))}
	f.codes[r] = c
	return c
}

// newInvisibleFont tworzy pustą czcionkę niewidocznej warstwy; kody dostaje w invisibleFonts.code.
func newInvisibleFont(index int) *invisibleFont {
	return &invisibleFont{dict: &model.FontDict{}, runes: make(map[byte]rune), next: 1, index: index}
}

// invisibleType3 zapisuje czcionkę Type 3 z kodami 1–last, z których każdy to ten sam znak szerokości 1 em,
// od -0,2 em do 0,8 em nad linią bazową (miejsce zaznaczenia jak u zwykłego tekstu), którego procedura
// nic nie rysuje. Kody są tylko do ostatniego użytego, żeby plik nie niósł 255 szerokości na zapas.
func invisibleType3(index, last int) model.FontType3 {
	differences := make(model.Differences, last)
	widths := make([]int, last)
	for code := 1; code <= last; code++ {
		differences[byte(code)] = "g"
		widths[code-1] = 1000
	}
	box := model.Rectangle{Llx: 0, Lly: -200, Urx: 1000, Ury: 800}
	return model.FontType3{
		FontBBox:   box,
		FontMatrix: model.Matrix{0.001, 0, 0, 0.001, 0, 0},
		CharProcs:  map[model.Name]model.ContentStream{"g": {Stream: model.Stream{Content: []byte("1000 0 0 -200 1000 800 d1")}}},
		Encoding:   &model.SimpleEncodingDict{Differences: differences},
		FirstChar:  1,
		Widths:     widths,
		FontDescriptor: &model.FontDescriptor{
			FontName: model.Name(fmt.Sprintf("GopdfgoTextLayer%d", index)),
			Flags:    model.Symbolic,
			FontBBox: box,
			Ascent:   800,
			Descent:  -200,
		},
	}
}

// invisibleCMap zapisuje CMap ToUnicode czcionki niewidocznej warstwy (kody jednobajtowe).
func invisibleCMap(runes map[byte]rune) []byte {
	var buf bytes.Buffer
	buf.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<00> <ff>\nendcodespacerange\n")
	var codes []int
	for code := 1; code <= 255; code++ {
		if _, ok := runes[byte(code)]; ok {
			codes = append(codes, code)
		}
	}
	for start := 0; start < len(codes); start += maxCMapBlock {
		end := min(start+maxCMapBlock, len(codes))
		fmt.Fprintf(&buf, "%d beginbfchar\n", end-start)
		for _, code := range codes[start:end] {
			fmt.Fprintf(&buf, "<%02x> <", code)
			for _, unit := range utf16.Encode([]rune{runes[byte(code)]}) {
				fmt.Fprintf(&buf, "%04x", unit)
			}
			buf.WriteString(">\n")
		}
		buf.WriteString("endbfchar\n")
	}
	buf.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend")
	return buf.Bytes()
}
