package htmlpdf

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/html/document"
	"github.com/polestorm/gopdfgo/internal/webrender/logger"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Math is one MathML formula of the document, handed to Options.Math.
type Math struct {
	// MathML is the <math> element with its content, serialized as XML in UTF-8: character references
	// are resolved to characters, and &, <, >, " and ' in text and attribute values are escaped
	// (&amp; &lt; &gt; &#34; &#39;). A namespace prefix of an XHTML document (<m:math>) is already removed.
	MathML []byte
	// Display reports a displayed formula (display="block").
	Display bool
}

// MathFunc typesets one formula as SVG. It returns a single <svg> element sized in em with a vertical-align
// that puts the baseline of the formula on the baseline of the text, as mathsvg.FromMathML of
// github.com/polestorm/gomathgo does. A returned error, or a result that is not a single <svg> element,
// leaves the formula as the engine shows it without a function (the text of its elements) and gives
// a warning.
type MathFunc func(Math) ([]byte, error)

// gopdfgo nie składa MathML sam (ADR 0057): wzór składa funkcja wywołującego, a silnik rysuje zwrócone SVG.
// Element <math> zostaje w drzewie (selektory autora, kolor, rozmiar pisma i znacznik Formula), a jego
// dzieci zastępuje jeden element <svg>. Wysokość wiersza elementu math jest wtedy zerowa: wzór jest
// w wierszu atomowy jak w przeglądarce z MathML Core, więc wiersz rośnie tylko o to, co wystaje poza
// odstęp akapitu, a wzór wystawiony ma wysokość samego wzoru.

// typesetMath zamienia treść każdego elementu <math> drzewa root na SVG z funkcji fn. Wzory zagnieżdżone
// w innym wzorze (annotation-xml) idą razem z zewnętrznym. Gdy source, MathML każdego wzoru trafia do PDF
// z tagami jako plik powiązany znacznika Formula (ADR 0059).
func typesetMath(root *html.Node, fn MathFunc, source bool) {
	count := 0
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Namespace == "math" && c.DataAtom == atom.Math {
				count++
				replaceMath(c, count, fn, source)
				continue
			}
			walk(c)
		}
	}
	walk(root)
}

// replaceMath składa jeden wzór; number to jego numer w dokumencie (do ostrzeżeń).
func replaceMath(node *html.Node, number int, fn MathFunc, embed bool) {
	text := document.FormulaText(node)
	warn := func(reason string) {
		logger.WarningLogger.Printf("MathML formula %d (%s) shown as text: %s\n", number, excerpt(text), reason)
	}
	var source bytes.Buffer
	if err := html.Render(&source, node); err != nil {
		warn(err.Error())
		return
	}
	if embed {
		node.Attr = append(node.Attr,
			html.Attribute{Namespace: document.ActualTextNamespace, Key: document.MathMLKey, Val: string(mathMLFile(source.Bytes()))},
			html.Attribute{Namespace: document.ActualTextNamespace, Key: document.MathMLNameKey, Val: fmt.Sprintf("formula-%d.mml", number)})
	}
	display := false
	if v, ok := attributeValue(node, "display"); ok {
		display = strings.EqualFold(strings.TrimSpace(v), "block")
	}
	out, err := fn(Math{MathML: source.Bytes(), Display: display})
	if err != nil {
		warn(err.Error())
		return
	}
	svg := singleSVG(out)
	if svg == nil {
		warn("the math function did not return a single <svg> element")
		return
	}
	// tekst wzoru znika z drzewa, więc zostaje tekstem alternatywnym znacznika Formula (ISO 14289-1 § 7.7)
	if _, ok := attributeValue(node, "alttext"); !ok && text != "" {
		node.Attr = append(node.Attr, html.Attribute{Key: "alttext", Val: text})
	}
	// zapis liniowy wzoru do kopiowania i wyszukiwania (/ActualText, ADR 0059), liczony przed usunięciem treści
	if linear := mathLinear(node); linear != "" {
		node.Attr = append(node.Attr, html.Attribute{Namespace: document.ActualTextNamespace, Key: document.ActualTextKey, Val: linear})
	}
	for c := node.FirstChild; c != nil; c = node.FirstChild {
		node.RemoveChild(c)
	}
	node.AppendChild(svg)
	presentationOverflow(svg)
	style := "line-height:0"
	for i, a := range node.Attr {
		if a.Namespace == "" && a.Key == "style" {
			node.Attr[i].Val = style + ";" + a.Val
			return
		}
	}
	node.Attr = append(node.Attr, html.Attribute{Key: "style", Val: style})
}

// mathMLFile zwraca MathML wzoru jako samodzielny plik XML: element główny dostaje przestrzeń nazw MathML,
// gdy autor jej nie podał (w HTML element <math> ma ją bez atrybutu xmlns).
func mathMLFile(source []byte) []byte {
	end := bytes.IndexByte(source, '>')
	if !bytes.HasPrefix(source, []byte("<math")) || end < 0 || bytes.Contains(source[:end], []byte("xmlns=")) {
		return source
	}
	out := append([]byte(`<math xmlns="http://www.w3.org/1998/Math/MathML"`), source[len("<math"):]...)
	return out
}

// presentationOverflow przenosi atrybut prezentacji overflow elementu <svg> (SVG 2 § 6.5, np.
// overflow="visible" z gomathgo) do jego stylu, bo silnik nie czyta atrybutów prezentacji zewnętrznego
// <svg> w HTML, a arkusz UA daje mu overflow: hidden. Bez tego wzór byłby przycinany do swojego pudełka
// i jako pudełko przycinające tworzyłby kontekst nakładania malowany po całym tekście strony, przez co
// czytniki PDF (Podgląd macOS) odrywały tekst wzoru od wiersza (ADR 0059).
func presentationOverflow(svg *html.Node) {
	value, ok := attributeValue(svg, "overflow")
	if !ok || strings.TrimSpace(value) == "" {
		return
	}
	declaration := "overflow:" + strings.TrimSpace(value)
	for i, a := range svg.Attr {
		if a.Namespace == "" && a.Key == "style" {
			// atrybut prezentacji ma niższą wagę niż styl w atrybucie, więc stoi przed nim
			svg.Attr[i].Val = declaration + ";" + a.Val
			return
		}
	}
	svg.Attr = append(svg.Attr, html.Attribute{Key: "style", Val: declaration})
}

// singleSVG parsuje wynik funkcji jak treść <body> i zwraca jedyny element <svg>; poza nim wolno tylko
// białe znaki i komentarze. Inny wynik daje nil.
func singleSVG(markup []byte) *html.Node {
	nodes, err := html.ParseFragment(bytes.NewReader(markup), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return nil
	}
	var svg *html.Node
	for _, n := range nodes {
		switch {
		case n.Type == html.CommentNode:
		case n.Type == html.TextNode && strings.TrimSpace(n.Data) == "":
		case n.Type == html.ElementNode && n.Namespace == "svg" && n.DataAtom == atom.Svg && svg == nil:
			svg = n
		default:
			return nil
		}
	}
	return svg
}

func attributeValue(node *html.Node, key string) (string, bool) {
	for _, a := range node.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// excerpt skraca tekst wzoru do ostrzeżenia.
func excerpt(text string) string {
	const limit = 40
	if r := []rune(text); len(r) > limit {
		text = string(r[:limit]) + "…"
	}
	return `"` + text + `"`
}

// htmlNode: w render parametr html zasłania pakiet.
type htmlNode = html.Node
