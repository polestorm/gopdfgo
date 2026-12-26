package svg

import (
	"strings"

	pa "github.com/polestorm/gopdfgo/internal/webrender/css/parser"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
	"golang.org/x/net/html"
)

// Podstawianie var() w atrybutach i właściwościach SVG (gopdfgo).

// geometryProperties to właściwości geometrii SVG 2 (§ 9.2 i in.), których wartość podstawiona przez
// var() musi być poprawną długością CSS (zob. substituteAttributeVars)
var geometryProperties = utils.NewSet("x", "y", "width", "height", "r", "rx", "ry", "cx", "cy")

// substituteAttributeVars podstawia var() w wartościach atrybutów i właściwości elementu (CSS Variables
// 1 § 3; atrybuty prezentacyjne są parsowane gramatyką właściwości CSS, SVG 2 § 6.6), np.
// r="var(--radii)". Zmienne bierze z kaskady dokumentu HTML (doc), a w samodzielnym dokumencie SVG
// z odziedziczonych właściwości niestandardowych („--x”) w attrs. Wartość, której nie da się podstawić,
// jest nieważna w chwili obliczania: właściwość dziedziczona bierze wartość rodzica, pozostałe wartość
// początkową. Wynik podstawienia jest parsowany jak CSS, więc dla właściwości geometrii liczba bez
// jednostki (inna niż 0) jest nieważna poza trybem zgodności wstecznej dokumentu HTML (Quirks Mode § 3.2;
// testy WPT css-var-on-length-attributes-*). Źródło nie znało var() w SVG.
func (attrs nodeAttributes) substituteAttributeVars(node *html.Node, parent nodeAttributes, doc *DocumentStyle) {
	lookup := func(name string) ([]pa.Token, bool) {
		v, ok := attrs[name]
		if doc != nil && doc.Variable != nil {
			v, ok = doc.Variable(node, name)
		}
		if !ok || strings.TrimSpace(v) == "" {
			return nil, false
		}
		return pa.Tokenize([]byte(v), true), true
	}
	for key, value := range attrs {
		if strings.HasPrefix(key, "--") || !strings.Contains(strings.ToLower(value), "var(") {
			continue
		}
		tokens, ok := pa.SubstituteVars(pa.Tokenize([]byte(value), true), lookup)
		resolved := strings.TrimSpace(pa.Serialize(tokens))
		if ok && geometryProperties.Has(key) && (doc == nil || !doc.Quirks) {
			if n, isNumber := singleNumber(tokens); isNumber && n != 0 {
				ok = false
			}
		}
		if ok && resolved != "" {
			attrs[key] = resolved
			continue
		}
		delete(attrs, key)
		if pv, has := parent[key]; has && !notInheritedAttributes.Has(key) {
			attrs[key] = pv
		}
	}
}

// singleNumber mówi, czy tokeny (bez odstępów) to jedna liczba bez jednostki.
func singleNumber(tokens []pa.Token) (float64, bool) {
	tokens = pa.RemoveWhitespace(tokens)
	if len(tokens) != 1 {
		return 0, false
	}
	if n, ok := tokens[0].(pa.Number); ok {
		return float64(n.ValueF), true
	}
	return 0, false
}
