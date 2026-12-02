package htmlpdf

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// parseMath parsuje fragment HTML i zwraca pierwszy element <math>.
func parseMath(t testing.TB, src string) *html.Node {
	node, err := findMath(src)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

// findMath parsuje fragment HTML i zwraca pierwszy element <math> (nil, gdy go nie ma).
func findMath(src string) (*html.Node, error) {
	doc, err := html.Parse(strings.NewReader("<!DOCTYPE html><body>" + src))
	if err != nil {
		return nil, err
	}
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil && found == nil; c = c.NextSibling {
			if mathElement(c, "math") {
				found = c
				return
			}
			walk(c)
		}
	}
	walk(doc)
	return found, nil
}

// TestMathLinear: zapis liniowy UnicodeMath dla każdego elementu MathML Core z listy w ADR 0057 (ADR 0059).
func TestMathLinear(t *testing.T) {
	cases := []struct{ name, mathml, want string }{
		{"tokeny", `<mi>x</mi><mo>+</mo><mn>1</mn>`, "x+1"},
		{"zmienne obok siebie", `<mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup>`, "E=mc^2"},
		{"nazwa funkcji", `<mi>sin</mi><mo>&#x2061;</mo><mi>x</mi>`, "sin x"},
		{"liczba po nazwie", `<mi>log</mi><mn>10</mn>`, "log 10"},
		{"zastosowanie funkcji", `<mi>f</mi><mo>&#x2061;</mo><mo>(</mo><mi>x</mi><mo>)</mo>`, "f(x)"},
		{"indeks górny", `<msup><mi>x</mi><mn>2</mn></msup>`, "x^2"},
		{"indeks dolny", `<msub><mi>α</mi><mi>i</mi></msub>`, "α_i"},
		{"oba indeksy", `<msubsup><mi>x</mi><mi>i</mi><mn>2</mn></msubsup>`, "x_i^2"},
		{"indeks złożony", `<msup><mi>x</mi><mrow><mi>n</mi><mo>+</mo><mn>1</mn></mrow></msup>`, "x^(n+1)"},
		{"koniec indeksu", `<msup><mi>e</mi><mn>2</mn></msup><mi>x</mi>`, "e^2 x"},
		{"ułamek prosty", `<mfrac><mn>1</mn><mn>2</mn></mfrac>`, "1/2"},
		{"ułamek złożony", `<mfrac><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><mi>c</mi></mfrac>`, "(a+b)/c"},
		{"bez kreski", `<mo>(</mo><mfrac linethickness="0"><mi>n</mi><mi>k</mi></mfrac><mo>)</mo>`, "(n¦k)"},
		{"pierwiastek", `<msqrt><mi>x</mi></msqrt>`, "√x"},
		{"pierwiastek złożony", `<msqrt><mi>a</mi><mo>+</mo><mi>b</mi></msqrt>`, "√(a+b)"},
		{"pierwiastek stopnia n", `<mroot><mi>x</mi><mn>3</mn></mroot>`, "√(3&x)"},
		{"suma z granicami", `<munderover><mo>∑</mo><mrow><mi>k</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></munderover><mi>k</mi>`, "∑_(k=1)^n k"},
		{"granica", `<munder><mi>lim</mi><mrow><mi>x</mi><mo>→</mo><mn>0</mn></mrow></munder>`, "lim_(x→0)"},
		{"granica jako operator", `<munder><mo movablelimits="true">lim</mo><mrow><mi>x</mi><mo>→</mo><mn>0</mn></mrow></munder>`, "lim_(x→0)"},
		{"kreska nad z CSS", `<mrow style="border-top:0.05em solid;padding-top:0.1em"><mi>y</mi></mrow>`, "y┴¯"},
		{"kreska nad grupą", `<mrow style="border-top:0.05em solid"><mi>A</mi><mi>B</mi></mrow>`, "(AB)┴¯"},
		{"kreska pod z CSS", `<mrow style="border-bottom: 1px solid"><mi>z</mi></mrow>`, "z┬_"},
		{"obramowanie bez kreski", `<mrow style="border-top:none"><mi>y</mi></mrow>`, "y"},
		{"nad", `<mover><mi>x</mi><mo>¯</mo></mover>`, "x┴¯"},
		{"pod", `<munder><mi>x</mi><mo>_</mo></munder>`, "x┬_"},
		{"macierz", `<mo>(</mo><mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd><mtd><mi>d</mi></mtd></mtr></mtable><mo>)</mo>`, "(■(a&b@c&d))"},
		{"macierz w potędze", `<msup><mrow><mo>(</mo><mtable><mtr><mtd><mi>a</mi></mtd></mtr></mtable><mo>)</mo></mrow><mrow><mo>−</mo><mn>1</mn></mrow></msup>`, "(■(a))^(−1)"},
		{"indeksy przed podstawą", `<mmultiscripts><mi>C</mi><mi>k</mi><none/><mprescripts/><mi>n</mi><none/></mmultiscripts>`, "_n C_k"},
		{"tekst", `<mi>x</mi><mtext>if</mtext><mi>y</mi>`, `x"if"y`},
		{"adnotacja pominięta", `<semantics><mi>x</mi><annotation encoding="application/x-tex">x</annotation></semantics>`, "x"},
		{"fantom pominięty", `<mi>x</mi><mphantom><mi>y</mi></mphantom>`, "x"},
		{"ramka", `<menclose notation="box"><mi>x</mi></menclose>`, "▭(x)"},
		{"białe znaki", `<mi> x </mi><mo> + </mo><mtext>  a   b </mtext>`, `x+"a b"`},
		{"odstęp z LaTeX-a", `<mi>x</mi><mo>,</mo><mtext>&#xA0;</mtext><mtext>&#xA0;</mtext><mo>−</mo><mi>∞</mi>`, "x, −∞"},
		{"odstępy obok siebie", `<mi>a</mi><mspace width="1em"/><mtext>&#x2003;</mtext><mspace width="1em"/><mi>b</mi>`, "a b"},
		{"odstęp na brzegu", `<mtext>&#xA0;</mtext><mi>x</mi><mspace width="1em"/>`, "x"},
		{"pusty", ``, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := mathLinear(parseMath(t, "<math>"+c.mathml+"</math>"))
			if got != c.want {
				t.Errorf("mathLinear(%s) = %q, oczekiwane %q", c.mathml, got, c.want)
			}
		})
	}
}

// TestMathLinearDeep: głęboko zagnieżdżony wzór kończy się szybko (każdy węzeł odwiedzany raz). Parser
// HTML przyjmuje najwyżej 512 otwartych elementów, więc to zarazem granica rekurencji.
func TestMathLinearDeep(t *testing.T) {
	const depth = 250
	src := "<math>" + strings.Repeat("<mfrac><mrow><mi>a</mi><mo>+</mo>", depth) + "<mi>x</mi>" +
		strings.Repeat("</mrow><mi>b</mi></mfrac>", depth) + "</math>"
	node := parseMath(t, src)
	start := time.Now()
	out := mathLinear(node)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("czas %v dla głębokości %d", d, depth)
	}
	if out == "" {
		t.Error("pusty zapis")
	}
}

// FuzzMathLinear: dowolny MathML daje zapis bez paniki, ten sam przy powtórzeniu, w poprawnym UTF-8.
func FuzzMathLinear(f *testing.F) {
	for _, s := range []string{
		`<mfrac><mi>a</mi><mi>b</mi></mfrac>`,
		`<msubsup><mo>∫</mo><mn>0</mn><mi>∞</mi></msubsup><msup><mi>e</mi><mrow><mo>−</mo><msup><mi>x</mi><mn>2</mn></msup></mrow></msup>`,
		`<mmultiscripts><mi>X</mi><mi>a</mi><mi>b</mi><mprescripts/><none/><mi>c</mi></mmultiscripts>`,
		`<mtable><mlabeledtr><mtd>1</mtd><mtd><mi>x</mi></mtd></mlabeledtr></mtable>`,
		`<mroot></mroot><msub/><munderover><mo>∑</mo></munderover>`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		node, err := findMath("<math>" + src + "</math>")
		if err != nil || node == nil {
			return
		}
		a := mathLinear(node)
		if b := mathLinear(node); a != b {
			t.Fatalf("różne wyniki: %q i %q", a, b)
		}
		if !utf8Valid(a) {
			t.Fatalf("niepoprawny UTF-8: %q", a)
		}
	})
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "�") == s }
