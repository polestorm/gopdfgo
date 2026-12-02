package htmlpdf

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Zapis liniowy wzoru MathML do /ActualText (ADR 0059): podzbiór UnicodeMath (Unicode Technical Note #28,
// „UnicodeMath, A Nearly Plain-Text Encoding of Mathematics”, wersja 3.2), pisany ze specyfikacji, bez
// zaglądania do innych konwerterów. Elementy według MathML Core § 3.
//
//	ułamek        a/b, (a+b)/(c+d); bez kreski (linethickness="0") a¦b
//	indeksy       x_i, x^2, x_i^2, x^(n+1); przed podstawą _a^b x (mmultiscripts)
//	pierwiastki   √x, √(a+b), √(n&x)
//	nad i pod     a┴b, a┬b; operator wielkości zmiennej (∑, ∫, lim…) ∑_(i=1)^n
//	tabela        ■(a&b@c&d)
//	ramka         ▭(x)
//	tekst         "tekst"
//
// Argument złożony z więcej niż jednego elementu dostaje nawiasy, które UnicodeMath przy składaniu
// usuwa; argument, który już jest w nawiasach, pierwiastkiem albo tabelą, ich nie dostaje. Wynik zależy
// tylko od drzewa, a każdy węzeł jest odwiedzany raz.

// mathLinear zwraca zapis liniowy elementu <math> (bez spacji na brzegach).
func mathLinear(node *html.Node) string {
	var w linearWriter
	w.children(node)
	return strings.TrimSpace(w.b.String())
}

type linearWriter struct {
	b strings.Builder
	// word: ostatnio zapisany znak kończy nazwę z kilku liter albo cyfr (np. „sin”), więc następna litera
	// albo cyfra musi być od niej oddzielona spacją
	word bool
	// open: ostatnio zapisany argument bez nawiasów (indeks, licznik) trwa w UnicodeMath, dopóki stoją po
	// nim litery i cyfry, więc następna litera albo cyfra musi być od niego oddzielona spacją
	open bool
}

// raw dopisuje znaki składni (nawiasy, operatory zapisu liniowego).
func (w *linearWriter) raw(s string) {
	w.b.WriteString(s)
	w.word, w.open = false, false
}

// space dopisuje odstęp (mspace, mtext z samych spacji, np. „\ ” z LaTeX-a); kilka odstępów z rzędu
// daje jedną spację, a odstęp na początku zapisu nic.
func (w *linearWriter) space() {
	if s := w.b.String(); s != "" && !strings.HasSuffix(s, " ") {
		w.raw(" ")
	}
}

// blank: tekst z samych odstępów, także niełamliwych (U+00A0, U+2000–200A, U+202F, U+3000…).
func blank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}

// mathElement: element MathML o danej nazwie.
func mathElement(n *html.Node, name string) bool {
	return n != nil && n.Type == html.ElementNode && n.Namespace == "math" && n.Data == name
}

// mathChildren zwraca dzieci-elementy węzła (tekst między elementami nie jest treścią wzoru, MathML
// Core § 2.1.3, poza elementami znakowymi).
func mathChildren(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

// unwrap schodzi przez elementy, które tylko grupują jedno dziecko (mrow, mstyle, mpadded, semantics…),
// żeby rozstrzygnąć, czy argument jest prosty.
func unwrap(n *html.Node) *html.Node {
	for {
		switch {
		case mathElement(n, "mrow"), mathElement(n, "mstyle"), mathElement(n, "mpadded"), mathElement(n, "merror"):
			kids := mathChildren(n)
			if len(kids) != 1 {
				return n
			}
			n = kids[0]
		case mathElement(n, "semantics"), mathElement(n, "maction"):
			kids := mathChildren(n)
			if len(kids) == 0 {
				return n
			}
			n = kids[0]
		default:
			return n
		}
	}
}

// tokenText zwraca tekst elementu znakowego: białe znaki na brzegach usunięte, wewnątrz zwinięte
// (MathML Core § 3.2), bez niewidocznych operatorów U+2061–U+2064 (zastosowanie funkcji, niewidoczne
// mnożenie, separator, plus), które przy kopiowaniu byłyby niewidocznym śmieciem.
func tokenText(n *html.Node) string {
	var raw strings.Builder
	var collect func(*html.Node)
	collect = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				raw.WriteString(c.Data)
			case html.ElementNode:
				collect(c)
			}
		}
	}
	collect(n)
	var out strings.Builder
	space := false
	for _, r := range raw.String() {
		switch {
		case r >= 0x2061 && r <= 0x2064:
			continue
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f':
			space = out.Len() > 0
			continue
		}
		if space {
			out.WriteByte(' ')
			space = false
		}
		out.WriteRune(r)
	}
	return out.String()
}

// simpleToken: tekst, który jako argument nie potrzebuje nawiasów (jeden znak, liczba, nazwa).
func simpleToken(s string) bool {
	if utf8.RuneCountInString(s) == 1 {
		return true
	}
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r) && r != '.' && r != ',' {
			return false
		}
	}
	return true
}

// fenced: mrow ujęty w nawiasy (pierwsze i ostatnie dziecko to mo z nawiasem otwierającym i zamykającym).
func fenced(n *html.Node) bool {
	if !mathElement(n, "mrow") {
		return false
	}
	kids := mathChildren(n)
	if len(kids) < 2 || !mathElement(kids[0], "mo") || !mathElement(kids[len(kids)-1], "mo") {
		return false
	}
	open, close := tokenText(kids[0]), tokenText(kids[len(kids)-1])
	o, _ := utf8.DecodeRuneInString(open)
	c, _ := utf8.DecodeRuneInString(close)
	return utf8.RuneCountInString(open) == 1 && utf8.RuneCountInString(close) == 1 &&
		unicode.Is(unicode.Ps, o) && unicode.Is(unicode.Pe, c)
}

// simple: argument, który w zapisie liniowym nie potrzebuje nawiasów.
func simple(n *html.Node) bool {
	n = unwrap(n)
	if n == nil || n.Type != html.ElementNode || n.Namespace != "math" {
		return false
	}
	switch n.Data {
	case "mi", "mn", "mo":
		return simpleToken(tokenText(n))
	case "msqrt", "mroot", "mtable", "menclose", "mtext", "ms":
		return true
	case "mrow":
		return fenced(n)
	}
	return false
}

// arg pisze argument operatora, w nawiasach, gdy nie jest prosty.
func (w *linearWriter) arg(n *html.Node) {
	if n == nil {
		w.raw("()")
		return
	}
	if simple(n) {
		w.node(n)
		w.open = true
		return
	}
	w.raw("(")
	w.node(n)
	w.raw(")")
}

// write dopisuje tekst elementu znakowego. Między dwoma znakami alfanumerycznymi wstawia spację, gdy
// któryś z nich należy do nazwy z kilku znaków („sin x”, nie „sinx”) albo gdy poprzedni kończy argument
// bez nawiasów („e^2 x”); pojedyncze zmienne stoją obok siebie jak w UnicodeMath („mc^2”).
func (w *linearWriter) write(s string) {
	if s == "" {
		return
	}
	next, _ := utf8.DecodeRuneInString(s)
	if w.b.Len() > 0 && alnum(next) {
		prev, _ := utf8.DecodeLastRuneInString(w.b.String())
		if alnum(prev) && (w.word || w.open || multiAlnum(s)) {
			w.raw(" ")
		}
	}
	w.b.WriteString(s)
	w.word, w.open = multiAlnum(s), false
}

// multiAlnum: tekst z kilku znaków, który zaczyna albo kończy się literą lub cyfrą (nazwa funkcji,
// liczba wielocyfrowa).
func multiAlnum(s string) bool {
	if utf8.RuneCountInString(s) < 2 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	return alnum(first) || alnum(last)
}

func alnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// children pisze dzieci-elementy kolejno.
func (w *linearWriter) children(n *html.Node) {
	for _, c := range mathChildren(n) {
		w.node(c)
	}
}

// largeOperator: podstawa munder/mover, której granice UnicodeMath pisze jako indeksy (∑_(i=1)^n,
// lim_(x→0)): operator z kategorii Sm w zakresie operatorów n-arnych albo nazwa funkcji (mi o kilku
// literach).
func largeOperator(n *html.Node) bool {
	n = unwrap(n)
	switch {
	case mathElement(n, "mo"):
		if v, ok := attributeValue(n, "movablelimits"); ok && strings.EqualFold(strings.TrimSpace(v), "true") {
			return true // granice pod i nad operatorem („lim”, „max” jako <mo>)
		}
		t := tokenText(n)
		r, size := utf8.DecodeRuneInString(t)
		return size == len(t) && (r >= 0x2200 && r <= 0x22FF || r >= 0x2A00 && r <= 0x2AFF) && r != '='
	case mathElement(n, "mi"):
		return utf8.RuneCountInString(tokenText(n)) > 1
	}
	return false
}

// node pisze jeden element.
func (w *linearWriter) node(n *html.Node) {
	if n.Type != html.ElementNode || n.Namespace != "math" {
		return
	}
	kids := mathChildren(n)
	at := func(i int) *html.Node {
		if i < len(kids) {
			return kids[i]
		}
		return nil
	}
	switch n.Data {
	case "mi", "mn", "mo":
		w.write(tokenText(n))
	case "mtext":
		if t := tokenText(n); blank(t) {
			if t != "" {
				w.space()
			}
		} else {
			w.write(`"` + t + `"`)
		}
	case "ms":
		w.write(`"` + tokenText(n) + `"`)
	case "mspace":
		w.space()
	case "mphantom", "annotation", "annotation-xml", "none", "mprescripts":
	case "semantics", "maction":
		if c := at(0); c != nil {
			w.node(c)
		}
	case "mfrac":
		w.arg(at(0))
		if thickness, ok := attributeValue(n, "linethickness"); ok && zeroLength(thickness) {
			w.raw("¦")
		} else {
			w.raw("/")
		}
		w.arg(at(1))
	case "msqrt":
		w.raw("√")
		if len(kids) == 1 && simple(kids[0]) {
			w.node(kids[0])
		} else {
			w.raw("(")
			w.children(n)
			w.raw(")")
		}
	case "mroot":
		w.raw("√(")
		if c := at(1); c != nil {
			w.node(c)
		}
		w.raw("&")
		if c := at(0); c != nil {
			w.node(c)
		}
		w.raw(")")
	case "msub", "msup", "msubsup":
		w.arg(at(0))
		switch n.Data {
		case "msub":
			w.raw("_")
			w.arg(at(1))
		case "msup":
			w.raw("^")
			w.arg(at(1))
		default:
			w.raw("_")
			w.arg(at(1))
			w.raw("^")
			w.arg(at(2))
		}
	case "munder", "mover", "munderover":
		limits := largeOperator(at(0))
		under, over := "┬", "┴"
		if limits {
			under, over = "_", "^"
		}
		w.arg(at(0))
		switch n.Data {
		case "munder":
			w.raw(under)
			w.arg(at(1))
		case "mover":
			w.raw(over)
			w.arg(at(1))
		default:
			w.raw(under)
			w.arg(at(1))
			w.raw(over)
			w.arg(at(2))
		}
	case "mmultiscripts":
		w.multiscripts(kids)
	case "mtable":
		w.raw("■(")
		for i, row := range kids {
			if i > 0 {
				w.raw("@")
			}
			cells := []*html.Node{row}
			if mathElement(row, "mtr") || mathElement(row, "mlabeledtr") {
				cells = mathChildren(row)
				if mathElement(row, "mlabeledtr") && len(cells) > 0 {
					cells = cells[1:] // etykieta wiersza nie należy do macierzy
				}
			}
			for j, cell := range cells {
				if j > 0 {
					w.raw("&")
				}
				if mathElement(cell, "mtd") {
					w.children(cell)
				} else {
					w.node(cell)
				}
			}
		}
		w.raw(")")
	case "menclose":
		w.raw("▭(")
		w.children(n)
		w.raw(")")
	default: // math, mrow, mstyle, mpadded, merror i elementy nieznane: treść kolejno
		if mark := ruleMark(n); mark != "" {
			if len(kids) == 1 && simple(kids[0]) {
				w.node(kids[0])
			} else {
				w.raw("(")
				w.children(n)
				w.raw(")")
			}
			w.raw(mark)
			return
		}
		w.children(n)
	}
}

// ruleMark: kreska nad albo pod grupą narysowana obramowaniem CSS (tak gomathgo zapisuje \overline, bo
// MathML Core nie ma menclose) daje w zapisie liniowym to samo co <mover> z ¯ albo
// <munder> z _ („y┴¯”).
func ruleMark(n *html.Node) string {
	style, _ := attributeValue(n, "style")
	style = strings.ToLower(style)
	switch {
	case ruleSide(style, "border-top"):
		return "┴¯"
	case ruleSide(style, "border-bottom"):
		return "┬_"
	}
	return ""
}

// ruleSide: deklaracja style rysuje kreskę po danej stronie (border-top: 0.05em solid; nie none ani hidden).
func ruleSide(style, property string) bool {
	for _, decl := range strings.Split(style, ";") {
		name, value, ok := strings.Cut(decl, ":")
		if !ok || strings.TrimSpace(name) != property {
			continue
		}
		return strings.Contains(value, "solid") || strings.Contains(value, "double")
	}
	return false
}

// multiscripts: podstawa, pary indeksów po niej, <mprescripts/> i pary indeksów przed nią
// (MathML Core § 3.4.3). Indeksy przed podstawą UnicodeMath pisze przed nią: _a^b x.
func (w *linearWriter) multiscripts(kids []*html.Node) {
	if len(kids) == 0 {
		return
	}
	var post, pre []*html.Node
	list := &post
	for _, c := range kids[1:] {
		if mathElement(c, "mprescripts") {
			list = &pre
			continue
		}
		*list = append(*list, c)
	}
	pairs := func(scripts []*html.Node) {
		for i := 0; i+1 < len(scripts); i += 2 {
			if !mathElement(scripts[i], "none") {
				w.raw("_")
				w.arg(scripts[i])
			}
			if !mathElement(scripts[i+1], "none") {
				w.raw("^")
				w.arg(scripts[i+1])
			}
		}
	}
	if len(pre) > 0 {
		pairs(pre)
		w.raw(" ")
	}
	w.arg(kids[0])
	pairs(post)
}

// zeroLength: wartość linethickness równa zeru („0”, „0px”, „0em”…).
func zeroLength(v string) bool {
	v = strings.TrimSpace(v)
	v = strings.TrimRight(v, "abcdefghijklmnopqrstuvwxyz%")
	v = strings.TrimLeft(v, "+-")
	if v == "" {
		return false
	}
	for _, r := range v {
		if r != '0' && r != '.' {
			return false
		}
	}
	return true
}
