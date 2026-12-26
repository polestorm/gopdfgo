package svg

import (
	"bytes"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/backend"
	"github.com/polestorm/gopdfgo/internal/webrender/css/validation"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// convert from html nodes to an intermediate svg tree

// svgContext is an intermediated representation of an SVG file,
// where CSS has been applied, and text has been processed
type svgContext struct {
	root *cascadedNode // with tag svg

	baseURL     string
	imageLoader ImageLoader
	urlFetcher  utils.UrlFetcher

	// to handle use tags
	defs map[string]*cascadedNode
	// ID of the current <use> target being resolved,
	// to prevent infinite recursion
	inUseIDs utils.Set

	// externalUses (gopdfgo): adresy (z fragmentem) celów <use> z innych plików, które są właśnie
	// rozwijane; wspólne dla wszystkich dokumentów jednego obrazu, chroni przed cyklem między plikami
	externalUses utils.Set

	// cache
	pathParser pathParser

	// document (gopdfgo) to korzeń całego dokumentu, w którym leży SVG (dla SVG w HTML: dokument
	// HTML); foreignHead to zapamiętane arkusze stylów dla treści foreignObject (zob. documentStyles)
	document    *html.Node
	foreignHead *string

	// fontFaces (gopdfgo): reguły @font-face samodzielnego dokumentu (zob. fontfaces.go)
	fontFaces *svgFontFaces
}

// newSVGContext converts from the html representation to an internal,
// simplified form, suitable for post-processing.
//
// The stylesheets are processed and applied, the values
// of the CSS properties begin stored as attributes.
//
// Inheritable attributes are cascaded and 'inherit' special values are resolved.
func newSVGContext(root *html.Node, baseURL string, urlFetcher utils.UrlFetcher, doc *DocumentStyle) (*svgContext, error) {
	// extract the root svg node, which is not
	// always the first one
	iter := utils.NewHtmlIterator(root, atom.Svg)
	if !iter.HasNext() {
		return nil, errors.New("missing <svg> element")
	}
	return buildSVGContext((*html.Node)(iter.Next()), baseURL, urlFetcher, doc), nil
}

// DocumentStyle (gopdfgo) to kaskada dokumentu HTML, w którym leży osadzony element <svg>. Elementy
// SVG w HTML są częścią dokumentu, więc dotyczą ich wszystkie jego arkusze (autora, w tym <style>
// wewnątrz <svg>, i użytkownika; SVG 2 § 6.1, § 6.3), a element główny dziedziczy po rodzicu HTML
// (CSS Cascade 4 § 7.2). Źródło stosowało tylko elementy <style> leżące wewnątrz <svg>. Dokument SVG
// rysowany jako obraz jest osobnym dokumentem i tej kaskady nie dostaje.
type DocumentStyle struct {
	// Declarations zwraca deklaracje arkuszy dokumentu pasujące do elementu, w rosnącej kolejności
	// kaskady (bez atrybutu style)
	Declarations func(element *html.Node) []validation.RawDeclaration
	// Inherited to wartości właściwości dziedziczonych od rodzica HTML elementu <svg>
	Inherited map[string]string
	// FontSize to obliczony rozmiar pisma rodzica w px (0: domyślny)
	FontSize Fl
	// Variable zwraca wartość zmiennej CSS elementu (do podstawienia var() w atrybutach)
	Variable func(element *html.Node, name string) (string, bool)
	// Quirks: dokument HTML w trybie zgodności wstecznej (zob. substituteAttributeVars)
	Quirks bool
}

// buildSVGContext (gopdfgo) to dalsza część newSVGContext dla podanego elementu głównego, który nie
// musi być elementem <svg> (dokument wskazany przez <use> z innego pliku, zob. fetchExternalUse).
func buildSVGContext(svgRoot *html.Node, baseURL string, urlFetcher utils.UrlFetcher, doc *DocumentStyle) *svgContext {
	stylesheets, trefs := fetchStyleAndTextRefs((*utils.HTMLNode)(svgRoot))
	var normalMatcher, importantMatcher matcher
	var fontFaces *svgFontFaces
	if doc == nil {
		normalMatcher, importantMatcher = parseStylesheets(stylesheets, baseURL, urlFetcher)
		fontFaces = collectFontFaces(stylesheets, baseURL, urlFetcher)
	}

	// build the SVG tree and apply style attribute
	var out svgContext
	out.baseURL = baseURL
	out.urlFetcher = urlFetcher
	out.defs = make(map[string]*cascadedNode)
	out.inUseIDs = make(utils.Set)
	out.document = svgRoot
	for out.document.Parent != nil {
		out.document = out.document.Parent
	}
	out.externalUses = make(utils.Set)
	out.fontFaces = fontFaces

	// may return nil to discard the node
	var buildTree func(node *html.Node, parentAttrs, parentRaw nodeAttributes) *cascadedNode

	// gopdfgo: parentRaw przechowuje wartości właściwości kolorów rodzica sprzed zamiany currentColor;
	// źródło dziedziczyło kolor już rozwiązany względem rodzica.
	buildTree = func(node *html.Node, parentAttrs, parentRaw nodeAttributes) *cascadedNode {
		// text is handled by the parent
		// style elements are no longer useful
		if node.Type != html.ElementNode || node.DataAtom == atom.Style {
			return nil
		}

		childAttrs := newNodeAttributes(node.Attr)
		// gopdfgo: skrót 'marker' nie jest atrybutem prezentacji (SVG 2 § 13.7.2), działa tylko z CSS
		delete(childAttrs, "marker")
		var presentation nodeAttributes
		if doc != nil {
			presentation = make(nodeAttributes, len(childAttrs))
			for k := range childAttrs {
				presentation[k] = ""
			}
		}
		// Apply style
		if doc != nil {
			childAttrs.applyDocumentStyle(doc.Declarations(node), presentation, node == svgRoot)
		} else {
			childAttrs.applyStyle(baseURL, (*html.Node)(node), normalMatcher, importantMatcher)
		}
		withVars := childAttrs.dropInvalid(node.Data)
		// Cascade attributes
		// gopdfgo: styl jest stosowany przed dziedziczeniem (dziedziczenie uzupełnia tylko brakujące
		// właściwości, więc wynik jest ten sam), żeby zapamiętać, które wartości są odziedziczone
		// (cascadedNode.inherited, zob. reinherit dla <use>)
		var inherited utils.Set
		for key, value := range parentAttrs {
			if _, isNotInherited := notInheritedAttributes[key]; !isNotInherited {
				if _, isSet := childAttrs[key]; !isSet {
					if raw, ok := parentRaw[key]; ok {
						value = raw
					}
					// gopdfgo: dziedziczy się wartość obliczona font-size (CSS Fonts 4 § 2.5), czyli
					// rozmiar rodzica; zapis względny rodzica („2em”) odniesiony drugi raz mnożył rozmiar
					// na każdym poziomie. drawNode liczy rozmiar z rozmiaru rodzica, więc wystarcza 1em.
					if key == "font-size" {
						value = "1em"
					}
					childAttrs[key] = value
					if inherited == nil {
						inherited = utils.Set{}
					}
					inherited.Add(key)
				}
			}
		}

		childAttrs.substituteAttributeVars((*html.Node)(node), parentAttrs, doc)

		// gopdfgo: wartością obliczoną currentColor jest słowo kluczowe (CSS Color 4 § 6.4), więc
		// dziedziczy się ono jako słowo i rozwiązuje względem 'color' elementu, który go używa
		// (np. treść <pattern> z fill="inherit", zastępczy kolor po url(...)). Źródło zamieniało tylko
		// dokładny zapis "currentColor" i dziedziczyło już rozwiązany kolor rodzica.
		for key, raw := range parentRaw {
			if childAttrs[key] == "inherit" {
				childAttrs[key] = raw
			}
		}
		if c := childAttrs["color"]; c == "inherit" || strings.EqualFold(c, "currentColor") {
			if pc, has := parentAttrs["color"]; has {
				childAttrs["color"] = pc
			} else {
				delete(childAttrs, "color")
			}
		}
		childRaw := nodeAttributes{}
		for key := range colorAttributes {
			v := childAttrs[key]
			if !currentColorRe.MatchString(v) {
				continue
			}
			childRaw[key] = v
			c, has := childAttrs["color"]
			if !has {
				c = "black"
			}
			childAttrs[key] = currentColorRe.ReplaceAllLiteralString(v, c)
		}

		// Handle 'inherit' values
		for key, value := range childAttrs {
			if value == "inherit" {
				childAttrs[key] = parentAttrs[key]
				if key == "font-size" { // gopdfgo: zob. wyżej
					childAttrs[key] = "1em"
				}
			}
		}

		if withVars { // wartości znane dopiero po podstawieniu var()
			childAttrs.dropInvalid(node.Data)
		}

		nodeSVG := &cascadedNode{
			tag:       node.Data,
			text:      (*utils.HTMLNode)(node).GetChildrenText(),
			attrs:     childAttrs,
			inherited: inherited,
		}

		// gopdfgo: dzieci <foreignObject> to treść HTML rysowana jako osobny dokument (zob. foreign.go),
		// a nie elementy SVG
		if strings.EqualFold(node.Data, "foreignObject") {
			nodeSVG.tag = "foreignObject"
			nodeSVG.foreign = node
		}

		// gopdfgo: w elementach tekstu treść stoi w kolejności dokumentu (SVG 2 § 11.8.2): tekst
		// za elementem potomnym staje się anonimowym fragmentem po nim. Źródło łączyło cały tekst
		// elementu przed potomkami, więc „A<tspan>B</tspan>C” dawało „ACB”.
		textContent := isTextContentTag(node.Data)
		if textContent {
			nodeSVG.text = nil
		}
		seenElement := false

		// recurse
		for child := node.FirstChild; child != nil && nodeSVG.foreign == nil; child = child.NextSibling {
			if textContent && child.Type == html.TextNode {
				if !seenElement {
					nodeSVG.text = append(nodeSVG.text, child.Data...)
				} else {
					nodeSVG.children = append(nodeSVG.children, anonymousTextNode([]byte(child.Data), childAttrs))
				}
				continue
			}
			if child.Type == html.ElementNode {
				seenElement = true
			}
			if childSVG := buildTree(child, childAttrs, childRaw); childSVG != nil {
				nodeSVG.children = append(nodeSVG.children, childSVG)
			}
		}

		// Fix text in text tags
		if node.Data == "text" || node.Data == "textPath" || node.Data == "a" {
			handleText(nodeSVG, true, true, trefs)
		}

		if ID := childAttrs["id"]; ID != "" {
			out.defs[ID] = nodeSVG
		}

		return nodeSVG
	}

	var rootParent nodeAttributes
	if doc != nil && len(doc.Inherited) != 0 {
		rootParent = make(nodeAttributes, len(doc.Inherited))
		for k, v := range doc.Inherited {
			rootParent[k] = v
		}
	}
	out.root = buildTree((*html.Node)(svgRoot), rootParent, nil)

	out.inheritDefs()

	return &out
}

// Handle inheritance of different defined elements lists.
func (tree *svgContext) inheritDefs() {
	// gopdfgo: stała kolejność, bo przy odwołaniach w kółko wynik zależy od elementu, od którego zaczynamy
	for _, id := range slices.Sorted(maps.Keys(tree.defs)) {
		if element := tree.defs[id]; isGradientTag(element.tag) || element.tag == "pattern" {
			tree.inheritElement(element)
		}
	}
}

// Recursively handle inheritance of defined element.
func (tree *svgContext) inheritElement(node *cascadedNode) {
	href := node.attrs["href"]
	url, err := utils.SafeUrljoin(tree.baseURL, href, true)
	if err != nil {
		return
	}
	delete(node.attrs, "href")

	parent := tree.defs[parseURLFragment(url)]
	// gopdfgo: wzorem gradientu może być tylko gradient, a wzorca tylko wzorzec (SVG 2 § 14.2.2 i § 14.3.2,
	// atrybut href). Źródło brało każdy element, także własnego przodka, np. <svg>.
	if parent == nil || (parent.tag != node.tag && !(isGradientTag(parent.tag) && isGradientTag(node.tag))) {
		return
	}
	tree.inheritElement(parent)
	for key, value := range parent.attrs {
		if _, in := node.attrs[key]; !in {
			node.attrs[key] = value
		}
	}
	// gopdfgo: element bez własnej treści przejmuje ją od wskazanego: gradient bez elementów <stop>
	// bierze stopnie wskazanego gradientu, wzorzec bez dzieci bierze dzieci wskazanego wzorca
	// (SVG 2 § 14.2.3 i § 14.3.3, atrybut href; test WPT href-gradient-element). Źródło przejmowało
	// tylko atrybuty, więc gradient z samym href nic nie rysował.
	if node.tag == "pattern" {
		if len(node.children) == 0 {
			node.children = templateContent(parent.children)
		}
	} else if !hasStops(node) && hasStops(parent) {
		node.children = templateContent(parent.children)
	}
}

func isGradientTag(tag string) bool { return tag == "linearGradient" || tag == "radialGradient" }

// definitionTags to elementy, które nie są rysowane wprost, tylko przez odwołanie do ich id.
var definitionTags = utils.NewSet("clipPath", "defs", "filter", "linearGradient", "marker", "mask", "pattern",
	"radialGradient", "symbol")

// templateContent (gopdfgo) kopiuje treść wzorca albo gradientu wskazanego przez href bez definicji: te są
// zarejestrowane w swoim pierwotnym miejscu. Element dziedziczący może sam leżeć w tej treści i współdzielone
// dzieci tworzyłyby wtedy cykl w drzewie (przepełnienie stosu w processNode).
func templateContent(children []*cascadedNode) []*cascadedNode {
	var out []*cascadedNode
	for _, child := range children {
		if definitionTags.Has(child.tag) {
			continue
		}
		clone := *child
		clone.children = templateContent(child.children)
		out = append(out, &clone)
	}
	return out
}

// hasStops mówi, czy gradient ma choć jeden element <stop> wśród dzieci.
func hasStops(node *cascadedNode) bool {
	for _, child := range node.children {
		if child.tag == "stop" {
			return true
		}
	}
	return false
}

// cascadedNode is a node in an SVG document.
// we use this intermediate representation to
// ease the cascading of the properties and the text handling
type cascadedNode struct {
	tag      string
	text     []byte
	attrs    nodeAttributes
	children []*cascadedNode

	// foreign (gopdfgo) to element <foreignObject> z drzewa wejściowego; jego dzieci nie są
	// przetwarzane jako SVG
	foreign *html.Node

	// inherited (gopdfgo): właściwości, których wartość pochodzi od rodzica (nie są określone
	// na elemencie)
	inherited utils.Set
}

// reinherit (gopdfgo) zwraca głęboką kopię poddrzewa, w której wartości odziedziczone pochodzą od
// parent zamiast od pierwotnych przodków: treść wstawiona przez <use> dziedziczy po elemencie <use>,
// a nie po swoim miejscu w dokumencie (SVG 2 § 5.6.3, drzewo cienia; testy WPT
// use-descendant-combinator-001, use-nested-symbol-001). Źródło przenosiło właściwości <use> tylko
// na sam element docelowy.
func (c *cascadedNode) reinherit(parent nodeAttributes) *cascadedNode {
	out := c.copy()
	out.inherited = utils.Set{}
	for key := range c.attrs {
		if c.inherited.Has(key) {
			delete(out.attrs, key)
		}
	}
	for key, value := range parent {
		if notInheritedAttributes.Has(key) {
			continue
		}
		if _, set := out.attrs[key]; set {
			continue
		}
		if key == "font-size" {
			value = "1em"
		}
		out.attrs[key] = value
		out.inherited.Add(key)
	}
	if len(c.children) != 0 {
		out.children = make([]*cascadedNode, len(c.children))
		for i, child := range c.children {
			out.children[i] = child.reinherit(out.attrs)
		}
	}
	return &out
}

// returns a copy
// attrs is deepcopied, but the children and text are shallow copied
func (c *cascadedNode) copy() cascadedNode {
	out := *c
	out.attrs = make(nodeAttributes, len(c.attrs))
	for k, v := range c.attrs {
		out.attrs[k] = v
	}
	return out
}

// nodeAttributes stores the raw attributes value of a node
//
// attributes will be updated in the post processing
// step due to the cascade
type nodeAttributes map[string]string

func newNodeAttributes(attrs []html.Attribute) nodeAttributes {
	out := make(nodeAttributes, len(attrs))
	for _, attr := range attrs {
		// gopdfgo: href bez przestrzeni nazw ma pierwszeństwo przed xlink:href (SVG 2 § 16.1.3,
		// test WPT href-textPath-element); źródło brało ten z atrybutów, który stał później
		if attr.Key == "href" && attr.Namespace == "xlink" {
			if _, has := out["href"]; has {
				continue
			}
		}
		out[attr.Key] = attr.Val
	}
	return out
}

func (na nodeAttributes) viewBox() (*Rectangle, error) {
	if attrValue := na["viewBox"]; attrValue != "" {
		v, err := parseViewbox(attrValue)
		// gopdfgo: ujemna szerokość albo wysokość unieważnia viewBox (SVG 2 § 8.6)
		if err == nil && (v.Width < 0 || v.Height < 0) {
			return nil, nil
		}
		return &v, err
	}
	return nil, nil
}

func (na nodeAttributes) fontSize() (Value, error) {
	attrValue, has := na["font-size"]
	if !has {
		attrValue = "1em"
	}
	return parseValue(attrValue)
}

func (na nodeAttributes) strokeWidth() (Value, error) {
	attrValue, has := na["stroke-width"]
	if !has {
		attrValue = "1px"
	}
	return parseValue(attrValue)
}

func (na nodeAttributes) aspectRatio() preserveAspectRatio {
	// gopdfgo: niepoprawna wartość działa jak brak atrybutu (SVG 2 § 8.6); w źródle panika
	if out, ok := parseRatioStrict(na["preserveAspectRatio"]); ok {
		return out
	}
	return parsePreserveAspectRatio("xMidYMid")
}

// default to black
func (na nodeAttributes) fill() (painter, error) {
	attrValue, has := na["fill"]
	if !has {
		attrValue = "black"
	}
	return newPainter(attrValue)
}

func (na nodeAttributes) lineCap() backend.StrokeCapMode {
	switch na["stroke-linecap"] {
	case "round":
		return backend.RoundCap
	case "square":
		return backend.SquareCap
	default:
		return backend.ButtCap
	}
}

func (na nodeAttributes) lineJoin() backend.StrokeJoinMode {
	switch na["stroke-linejoin"] {
	case "round":
		return backend.Round
	case "bevel":
		return backend.Bevel
	default:
		return backend.Miter
	}
}

func (na nodeAttributes) miterLimit() (Fl, error) {
	attrValue, has := na["stroke-miterlimit"]
	if !has {
		attrValue = "4"
	}
	v, err := strconv.ParseFloat(attrValue, 32)
	if v < 0 {
		v = 4
	}
	return Fl(v), err
}

func (na nodeAttributes) display() bool {
	attrValue := na["display"]
	return attrValue != "none"
}

func (na nodeAttributes) visible() bool {
	attrValue := na["visibility"]
	// gopdfgo: visibility: collapse działa w SVG jak hidden (CSS Display 3 § 4, SVG 2 § 13.5)
	visible := attrValue != "hidden" && attrValue != "collapse"
	return na.display() && visible
}

func (na nodeAttributes) spacePreserve() bool {
	return na["space"] == "preserve"
}

// walk the tree to extract content needed to build the SVG tree
func fetchStyleAndTextRefs(root *utils.HTMLNode) ([][]byte, map[string][]byte) {
	var (
		stylesheets [][]byte
		trefs       = make(map[string][]byte)
	)
	iter := root.Iter()
	for iter.HasNext() {
		node := iter.Next()
		if css := handleStyleElement(node); len(css) != 0 {
			stylesheets = append(stylesheets, css)
			continue
		}

		// register text refs
		if id := node.Get("id"); id != "" {
			trefs[id] = node.GetChildrenText()
		}
	}
	return stylesheets, trefs
}

var (
	replacerPreserve   = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")
	replacerNoPreserve = strings.NewReplacer("\n", "", "\r", "", "\t", " ")
)

// replace newlines by spaces, and merge spaces if not preserved.
func processWhitespace(text []byte, preserveSpace bool) []byte {
	if preserveSpace {
		return []byte(replacerPreserve.Replace(string(text)))
	}
	return []byte(replacerNoPreserve.Replace(string(text)))
}

// handle text node by fixing whitespaces and flattening tails,
// updating node 'children' and 'text'
func handleText(node *cascadedNode, trailingSpace, textRoot bool, trefs map[string][]byte) bool {
	preserve := node.attrs.spacePreserve()
	node.text = processWhitespace(node.text, preserve)
	if trailingSpace && !preserve {
		node.text = bytes.TrimLeft(node.text, " ")
	}

	if len(node.text) != 0 {
		trailingSpace = bytes.HasSuffix(node.text, []byte{' '})
	}

	var newChildren []*cascadedNode
	for _, child := range node.children {
		if child.tag == "tref" {
			// Retrieve the referenced node and get its flattened text
			// and remove the node children.
			// gopdfgo: tekst tref stoi w miejscu elementu, jako anonimowy fragment z jego stylem
			id := parseURLFragment(child.attrs["href"])
			child = anonymousTextNode(trefs[id], child.attrs)
		}

		trailingSpace = handleText(child, trailingSpace, false, trefs)

		newChildren = append(newChildren, child)
	}

	node.children = newChildren

	// gopdfgo: spacja na końcu całego tekstu znika także wtedy, gdy stoi w ostatnim potomku
	// (tekst za ostatnim tspan jest teraz anonimowym fragmentem); źródło obcinało ją tylko w
	// elemencie bez potomków
	if textRoot {
		if last := lastTextNode(node); last != nil && !last.attrs.spacePreserve() {
			last.text = bytes.TrimRight(last.text, " ")
		}
	}

	return trailingSpace
}

// lastTextNode (gopdfgo) zwraca ostatni w kolejności dokumentu element z niepustym tekstem.
func lastTextNode(node *cascadedNode) *cascadedNode {
	for i := len(node.children) - 1; i >= 0; i-- {
		if last := lastTextNode(node.children[i]); last != nil {
			return last
		}
	}
	if len(node.text) != 0 {
		return node
	}
	return nil
}

// isTextContentTag (gopdfgo) mówi, czy element jest elementem treści tekstu (SVG 2 § 11.2).
func isTextContentTag(tag string) bool {
	return tag == "text" || tag == "tspan" || tag == "textPath" || tag == "a" || tag == "tref"
}

// anonymousTextNode (gopdfgo) tworzy anonimowy fragment tekstu z dziedziczonymi właściwościami
// rodzica (bez atrybutów pozycji i innych niedziedziczonych).
func anonymousTextNode(text []byte, parentAttrs nodeAttributes) *cascadedNode {
	attrs := nodeAttributes{}
	inherited := utils.Set{}
	for key, value := range parentAttrs {
		if _, isNotInherited := notInheritedAttributes[key]; !isNotInherited {
			attrs[key] = value
			inherited.Add(key)
		}
	}
	return &cascadedNode{tag: "tspan", text: append([]byte(nil), text...), attrs: attrs, inherited: inherited}
}

// these attributes are not cascaded
var notInheritedAttributes = utils.NewSet(
	"clip",
	"clip-path",
	"filter",
	"height",
	"id",
	"mask",
	"opacity",
	"overflow",
	"rotate",
	"stop-color",
	"stop-opacity",
	"style",
	"transform",
	"transform-origin",
	"transform-box", // gopdfgo: CSS Transforms 1 § 7, niedziedziczona
	"translate",     // gopdfgo: CSS Transforms 2 § 5.1, niedziedziczone
	"scale",
	"viewBox",
	"width",
	"x",
	"y",
	"dx",
	"dy",
	"href",
	// gopdfgo: atrybuty warunkowe (SVG 2 § 5.8.1) dotyczą tylko swojego elementu
	"requiredExtensions",
	"requiredFeatures",
	"systemLanguage",
	"vector-effect", // gopdfgo: SVG 2 § 13.2, niedziedziczona
	// gopdfgo: atrybuty textLength, lengthAdjust i atrybuty textPath dotyczą tylko swojego elementu
	// (SVG 2 § 11.10.3, 11.11); dziedziczone rozciągały każdy tspan osobno
	"textLength",
	"lengthAdjust",
	"path",
	"startOffset",
	// gopdfgo: display nie jest dziedziczona (CSS Display 3 § 2); poddrzewo z display: none i tak nie
	// jest rysowane (drawNode nie schodzi do dzieci), a źródło dziedzicząc ją ukrywało też treść
	// <marker>, <pattern> i celów <use> leżących w takim poddrzewie (test WPT marker-007)
	"display",
	// gopdfgo: flood-color, flood-opacity i lighting-color nie są dziedziczone (Filter Effects 1 § 9.13, § 9.22)
	"flood-color",
	"flood-opacity",
	"lighting-color",
)

// currentColorRe znajduje słowo kluczowe currentColor (bez względu na wielkość liter).
var currentColorRe = regexp.MustCompile(`(?i)\bcurrentcolor\b`)

var colorAttributes = utils.NewSet(
	"fill",
	"flood-color",
	"lighting-color",
	"stop-color",
	"stroke",
)
