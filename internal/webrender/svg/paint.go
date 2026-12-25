package svg

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/backend"
	"github.com/polestorm/gopdfgo/internal/webrender/css/parser"
	"github.com/polestorm/gopdfgo/internal/webrender/matrix"
	"github.com/polestorm/gopdfgo/internal/webrender/text"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
)

// handle painter for fill and stroke values

// painter is either a simple RGBA color,
// or a reference to a more complex `paintServer`
type painter struct {
	// value of the url attribute, refering
	// to a paintServer element
	refID string

	color parser.RGBA

	// if 'false', no painting occurs (not the same as black)
	valid bool

	// gopdfgo: context to context-fill (1) albo context-stroke (2), SVG 2 § 13.4.1
	context uint8
}

const (
	contextFill   = 1
	contextStroke = 2
)

// paintContext (gopdfgo) to element kontekstu dla context-fill/context-stroke (SVG 2 § 13.4.1):
// kształt, do którego rysujemy znacznik, albo element <use>, którego treść rysujemy.
type paintContext struct {
	fill, stroke               painter
	fillOpacity, strokeOpacity Fl
	node                       *svgNode
}

// withPaintContext rysuje f z elementem kontekstu node; jego własne wartości context-* rozwiązują
// się względem kontekstu nadrzędnego.
func (svg *SVGImage) withPaintContext(node *svgNode, f func()) {
	saved := svg.paintContext
	ctx := &paintContext{node: node, fill: node.fill, stroke: node.stroke,
		fillOpacity: node.fillOpacity, strokeOpacity: node.strokeOpacity}
	ctx.fill, _ = svg.resolveContextPainter(node.fill)
	ctx.stroke, _ = svg.resolveContextPainter(node.stroke)
	svg.paintContext = ctx
	f()
	svg.paintContext = saved
}

// resolveContextPainter zamienia context-fill/context-stroke na farbę elementu kontekstu (bez
// elementu kontekstu: none). Zwraca też węzeł kontekstu dla serwerów farby.
func (svg *SVGImage) resolveContextPainter(pt painter) (painter, *svgNode) {
	if pt.context == 0 {
		return pt, nil
	}
	ctx := svg.paintContext
	if ctx == nil {
		return painter{}, nil
	}
	if pt.context == contextFill {
		return ctx.fill, ctx.node
	}
	return ctx.stroke, ctx.node
}

// parse a fill or stroke attribute
func newPainter(attr string) (painter, error) {
	attr = strings.TrimSpace(attr)
	if attr == "" || attr == "none" {
		return painter{}, nil
	}

	var out painter
	switch attr {
	case "context-fill":
		return painter{valid: true, context: contextFill}, nil
	case "context-stroke":
		return painter{valid: true, context: contextStroke}, nil
	}
	if strings.HasPrefix(attr, "url(") {
		if i := strings.IndexByte(attr, ')'); i != -1 {
			out.refID = parseURLFragment(attr[:i])
			attr = attr[i+1:] // skip the )
		} else {
			return out, fmt.Errorf("invalid url in color '%s'", attr)
		}
	}

	color := parser.ParseColorString(attr)
	// currentColor has been resolved during tree building
	out.color = color.RGBA
	out.valid = true

	return out, nil
}

// ensure that v is positive and equal to offset modulo total
func clampModulo(offset, total Fl) Fl {
	if offset < 0 { // shift to [0, dashesLength]
		offset = -offset
		quotient := utils.Floor(offset / total)
		remainder := offset - quotient*total
		return total - remainder
	}
	return offset
}

func (dims drawingDims) resolveDashes(dashArray []Value, dashOffset Value) ([]Fl, Fl) {
	dashes := make([]Fl, len(dashArray))
	var dashesLength Fl
	for i, v := range dashArray {
		dashes[i] = dims.length(v)
		if dashes[i] < 0 {
			return nil, 0
		}
		dashesLength += dashes[i]
	}
	if dashesLength == 0 {
		return nil, 0
	}
	// gopdfgo: lista o nieparzystej długości jest powtarzana, by dała parzystą (SVG 2 § 13.5.6),
	// więc okres wzoru to podwójna suma; źródło brało modulo pojedynczej sumy i ujemne
	// stroke-dashoffset przesuwało wzór o złą fazę (test WPT negative-dashoffset-odd-dasharray)
	if len(dashes)%2 == 1 {
		dashes = append(dashes, dashes...)
		dashesLength *= 2
	}
	offset := dims.length(dashOffset)
	offset = clampModulo(offset, dashesLength)
	return dashes, offset
}

// directGradientFill (gopdfgo) zwraca rysowanie wypełnienia gradientem bez wzorca (zob.
// gradient.directFill) albo nil, gdy wypełnienie elementu nie jest takim gradientem.
func (svg *SVGImage) directGradientFill(node *svgNode, dims drawingDims) func(dst backend.Canvas) {
	fill, fillNode := svg.resolveContextPainter(node.fill)
	if !fill.valid {
		return nil
	}
	if fillNode == nil {
		fillNode = node
	}
	gr, ok := svg.definitions.paintServers[fill.refID].(gradient)
	if !ok {
		return nil
	}
	return gr.directFill(fillNode, node.fillOpacity, dims)
}

// apply fill and stroke painters
// gopdfgo: skipFill pomija wypełnienie, narysowane już przez directGradientFill
func (svg *SVGImage) applyPainters(dst backend.Canvas, node *svgNode, dims drawingDims, skipFill bool) (doFill, doStroke bool) {
	strokeWidth := dims.length(node.strokeWidth)
	fill, fillNode := svg.resolveContextPainter(node.fill)
	stroke, strokeNode := svg.resolveContextPainter(node.stroke)
	if fillNode == nil {
		fillNode = node
	}
	if strokeNode == nil {
		strokeNode = node
	}
	doFill = fill.valid && !skipFill
	doStroke = stroke.valid && strokeWidth > 0

	// fill
	if doFill {
		svg.applyPainter(dst, fillNode, fill, node.fillOpacity, dims, false)
	}

	// stroke
	if doStroke {
		svg.applyPainter(dst, strokeNode, stroke, node.strokeOpacity, dims, true)

		// stroke options
		dashes, offset := dims.resolveDashes(node.dashArray, node.dashOffset)
		// gopdfgo: vector-effect: non-scaling-stroke (SVG 2 § 13.2) liczy obrys w układzie gospodarza
		// (zob. hostScale), więc grubość i kreskowanie dzielimy przez skalę bieżącego układu
		// użytkownika względem niego. Ścieżka zostaje w układzie użytkownika, przy skali niejednorodnej
		// to przybliżenie (pióro staje się elipsą). Źródło tej właściwości nie znało.
		if node.nonScalingStroke {
			if scale := svg.hostScale(dst); scale > 0 && scale != 1 {
				strokeWidth /= scale
				for i := range dashes {
					dashes[i] /= scale
				}
				offset /= scale
			}
		}
		dst.State().SetDash(dashes, offset)

		dst.State().SetLineWidth(strokeWidth)
		dst.State().SetStrokeOptions(node.strokeOptions)
	}

	return
}

// hostScale (gopdfgo) zwraca średnią skalę (pierwiastek z modułu wyznacznika) przekształcenia
// z bieżącego układu użytkownika do układu gospodarza, czyli układu, w którym wywołano Draw (pole
// obrazu w pikselach CSS). Przeglądarki nie wliczają do niego przekształceń CSS przodków ani samego
// zewnętrznego <svg> (testy WPT non-scaling-stroke-outer-svg-transform, -paint-server-transform).
// Wyznacznik złożenia jest iloczynem wyznaczników, więc kolejność składania nie gra roli.
func (svg *SVGImage) hostScale(dst backend.Canvas) Fl {
	return transformScale(dst.State().GetTransform()) * svg.hostBaseScale
}

func transformScale(mat matrix.Transform) Fl {
	return Fl(math.Sqrt(math.Abs(float64(mat.Determinant()))))
}

func newPaintOp(fill, stroke, evenOdd bool) backend.PaintOp {
	var op backend.PaintOp
	if fill {
		if evenOdd {
			op |= backend.FillEvenOdd
		} else {
			op |= backend.FillNonZero
		}
	}
	if stroke {
		op |= backend.Stroke
	}
	return op
}

// apply the given painter to the given node, outputing the
// the result in `dst`
// opacity is an additional opacity factor
func (svg *SVGImage) applyPainter(dst backend.Canvas, node *svgNode, pt painter, opacity Fl, dims drawingDims, stroke bool) {
	if !pt.valid {
		return
	}

	// check for a paintServer
	if ps := svg.definitions.paintServers[pt.refID]; ps != nil {
		wasPainted := ps.paint(dst, node, opacity, dims, svg.textContext, stroke)
		if wasPainted {
			return
		} // else default to a plain color
	}

	pt.color.A *= opacity // apply the opacity factor
	dst.State().SetColorRgba(pt.color, stroke)
}

// gradient or pattern
type paintServer interface {
	// setup the "color" for the given `node`
	paint(dst backend.Canvas, node *svgNode, opacity Fl, dims drawingDims, textContext text.TextLayoutContext, stroke bool) bool
}

// either linear or radial
type gradientKind interface {
	isGradient()
}

func (gradientLinear) isGradient() {}
func (gradientRadial) isGradient() {}

type gradientLinear struct {
	x1, y1, x2, y2 Value
}

func newGradientLinear(node *cascadedNode) (out gradientLinear, err error) {
	out.x1, err = parseValue(node.attrs["x1"])
	if err != nil {
		return out, err
	}
	out.y1, err = parseValue(node.attrs["y1"])
	if err != nil {
		return out, err
	}
	out.x2, err = parseValue(node.attrs["x2"])
	if err != nil {
		return out, err
	}
	out.y2, err = parseValue(node.attrs["y2"])
	if err != nil {
		return out, err
	}

	// default values
	if out.x2.U == 0 {
		out.x2 = Value{100, Perc} // 100%
	}

	return out, nil
}

type gradientRadial struct {
	// if fx or fy are empty, they should default to
	// the resolved values of cx and cy
	cx, cy, r, fx, fy, fr Value
}

func newGradientRadial(node *cascadedNode) (out gradientRadial, err error) {
	cx, cy, r := node.attrs["cx"], node.attrs["cy"], node.attrs["r"]
	if cx == "" {
		cx = "50%"
	}
	if cy == "" {
		cy = "50%"
	}
	if r == "" {
		r = "50%"
	}
	fx, fy, fr := node.attrs["fx"], node.attrs["fy"], node.attrs["fr"]

	out.cx, err = parseValue(cx)
	if err != nil {
		return out, err
	}
	out.cy, err = parseValue(cy)
	if err != nil {
		return out, err
	}
	out.r, err = parseValue(r)
	if err != nil {
		return out, err
	}
	out.fx, err = parseValue(fx)
	if err != nil {
		return out, err
	}
	out.fy, err = parseValue(fy)
	if err != nil {
		return out, err
	}
	out.fr, err = parseValue(fr)
	if err != nil {
		return out, err
	}

	return out, nil
}

// gradient specification, prior to resolving units
type gradient struct {
	kind gradientKind

	spreadMethod GradientSpread // default to NoRepeat

	positions []Value
	colors    []parser.RGBA

	transforms []transform

	isUnitsUserSpace bool
}

// parse a linearGradient or radialGradient node
func newGradient(node *cascadedNode) (out gradient, err error) {
	for _, child := range node.children {
		if child.tag != "stop" { // gopdfgo: <desc>, <title>, <animate> nie są stopniami (SVG 2 § 14.2.4)
			continue
		}
		position, err := parseValue(child.attrs["offset"])
		if err != nil {
			return out, err
		}

		sc, has := child.attrs["stop-color"]
		if !has {
			sc = "black"
		}
		stopColor := parser.ParseColorString(sc).RGBA

		stopColor.A, err = parseOpacity(child.attrs["stop-opacity"])
		if err != nil {
			return out, err
		}

		out.positions = append(out.positions, position)
		out.colors = append(out.colors, stopColor)
	}

	out.isUnitsUserSpace = node.attrs["gradientUnits"] == "userSpaceOnUse"
	switch node.attrs["spreadMethod"] {
	case "repeat":
		out.spreadMethod = Repeat
	case "reflect":
		out.spreadMethod = Reflect
		// default NoRepeat
	}

	out.transforms, err = parseTransform(node.attrs["gradientTransform"])
	if err != nil {
		return out, err
	}

	switch node.tag {
	case "linearGradient":
		out.kind, err = newGradientLinear(node)
		if err != nil {
			return out, fmt.Errorf("invalid linear gradient: %s", err)
		}
	case "radialGradient":
		out.kind, err = newGradientRadial(node)
		if err != nil {
			return out, fmt.Errorf("invalid radial gradient: %s", err)
		}
	default:
		panic("unexpected node tag " + node.tag)
	}

	return out, nil
}

func (gr gradient) paint(dst backend.Canvas, node *svgNode, opacity Fl, dims drawingDims, textContext text.TextLayoutContext, stroke bool) bool {
	if len(gr.colors) == 0 {
		return false
	}

	// gopdfgo: fill-opacity i stroke-opacity działają na serwer farby jak na kolor (SVG 2 § 13.4);
	// źródło je tu pomijało
	if opacity != 1 {
		gr.colors = slices.Clone(gr.colors)
		for i := range gr.colors {
			gr.colors[i].A *= opacity
		}
	}

	if len(gr.colors) == 1 { // actually solid
		dst.State().SetColorRgba(gr.colors[0], stroke)
		return true
	}

	laidOutGradient, mt, width, height, ok := gr.layout(node, dims, stroke)
	if !ok {
		return false
	}

	if laidOutGradient.Kind == "solid" {
		dst.Rectangle(0, 0, width, height)
		dst.State().SetColorRgba(laidOutGradient.Colors[0], false)
		dst.Paint(backend.FillNonZero)
		return true
	}

	pattern := dst.NewGroup(0, 0, width, height)
	pattern.DrawGradient(laidOutGradient, dims.concreteWidth, dims.concreteHeight)
	dst.State().SetColorPattern(pattern, width, height, mt, stroke)
	return true
}

// layout (gopdfgo, wydzielone z paint) rozkłada gradient dla elementu node: zwraca układ gradientu,
// jego położenie mt w bieżącym układzie użytkownika i rozmiar komórki (width, height).
func (gr gradient) layout(node *svgNode, dims drawingDims, stroke bool) (laidOutGradient backend.GradientLayout, mt matrix.Transform, width, height Fl, ok bool) {
	bbox, ok := node.resolveBoundingBox(dims, stroke)
	if !ok {
		return laidOutGradient, mt, 0, 0, false
	}

	x, y := bbox.X, bbox.Y
	width, height = bbox.Width, bbox.Height
	if gr.isUnitsUserSpace {
		width, height = dims.innerWidth, dims.innerHeight
	}

	// resolve positions values
	positions := make([]Fl, len(gr.positions))
	var previousPos Fl
	for i, p := range gr.positions {
		pos := p.Resolve(dims.fontSize, 1)
		positions[i] = max(pos, previousPos) // ensure positions is increasing
		previousPos = positions[i]           // gopdfgo: największe dotąd położenie, nie surowe (SVG 2 § 14.2.4)
	}
	colors := append([]parser.RGBA(nil), gr.colors...)

	switch gr.spreadMethod {
	case Repeat, Reflect:
		if positions[0] > 0 {
			positions = append([]Fl{0}, positions...)
			colors = append([]parser.RGBA{colors[0]}, colors...)
		}
		if positions[len(positions)-1] < 1 {
			positions = append(positions, 1)
			colors = append(colors, colors[len(colors)-1])
		}
	default:
		// Add explicit colors at boundaries if needed, because PDF doesn’t
		// extend color stops that are not displayed
		if positions[0] == positions[1] {
			if _, isRadial := gr.kind.(gradientRadial); isRadial {
				// avoid negative radius for radial gradients
				positions = append([]Fl{0}, positions...)
			} else {
				positions = append([]Fl{positions[0] - 1}, positions...)
			}
			colors = append([]parser.RGBA{colors[0]}, colors...)
		}
		if L := len(positions); positions[L-2] == positions[L-1] {
			positions = append(positions, positions[L-1]+1)
			colors = append(colors, colors[len(colors)-1])
		}
	}

	mt = matrix.Translation(x, y)
	switch kind := gr.kind.(type) {
	case gradientLinear:
		x1 := kind.x1.Resolve(dims.fontSize, 1)
		y1 := kind.y1.Resolve(dims.fontSize, 1)
		x2 := kind.x2.Resolve(dims.fontSize, 1)
		y2 := kind.y2.Resolve(dims.fontSize, 1)
		if gr.isUnitsUserSpace {
			x1 -= x
			y1 -= y
			x2 -= x
			y2 -= y
		} else {
			length := min(width, height)
			x1 *= length
			y1 *= length
			x2 *= length
			y2 *= length

			// update the transformation matrix
			var a, d Fl = 1, 1
			if height < width {
				a = width / height
			} else {
				d = height / width
			}
			// gopdfgo: skalowanie do proporcji prostokąta otaczającego działa w jego układzie, po
			// przesunięciu do (x, y), jak dla gradientu radialnego niżej; źródło składało je przed
			// przesunięciem (LeftMultBy), więc gradient w prostokącie innym niż kwadrat był przesunięty
			// o (a-1)·x i jego początek wypadał poza kształtem (SVG 1.1 § 13.2.2, gradientUnits)
			mt.RightMultBy(matrix.Scaling(a, d))
		}
		dx, dy := x2-x1, y2-y1
		vectorLength := utils.Hypot(dx, dy)
		laidOutGradient = gr.spreadMethod.LinearGradient(positions, colors, x1, y1, dx, dy, vectorLength)
	case gradientRadial:
		cx := kind.cx.Resolve(dims.fontSize, 1)
		cy := kind.cy.Resolve(dims.fontSize, 1)
		r := kind.r.Resolve(dims.fontSize, 1)

		fx, fy := cx, cy
		if kind.fx.U != 0 {
			fx = kind.fx.Resolve(dims.fontSize, width)
		}
		if kind.fy.U != 0 {
			fy = kind.fy.Resolve(dims.fontSize, height)
		}
		fr := kind.fr.Resolve(dims.fontSize, 1)
		if gr.isUnitsUserSpace {
			cx -= x
			cy -= y
			fx -= x
			fy -= y
		} else {
			length := min(width, height)
			cx *= length
			cy *= length
			r *= length
			fx *= length
			fy *= length
			fr *= length

			// update the transformation matrix
			var a, d Fl = 1, 1
			if height < width {
				a = width / height
			} else {
				d = height / width
			}
			mt.RightMultBy(matrix.Scaling(a, d))
		}

		laidOutGradient = gr.spreadMethod.RadialGradient(positions, colors, fx, fy, fr, cx, cy, r, width, height)
	}

	laidOutGradient.Reapeating = gr.spreadMethod != NoRepeat

	if trs := gr.transforms; len(trs) != 0 {
		mat := aggregateTransforms(trs, dims.fontSize, dims.normalizedDiagonal)
		mt.LeftMultBy(mat)
	}
	return laidOutGradient, mt, width, height, true
}

// directFill (gopdfgo) przygotowuje wypełnienie kształtu gradientem bez wzorca kafelkowego: zwraca
// funkcję, która rysuje gradient w bieżącej ścieżce przycinania, albo nil, gdy wypełnienie trzeba
// ustawić jak dotąd przez paint (gradient pusty, jednobarwny, bez prostokąta otaczającego).
// Gradient SVG pokrywa całą płaszczyznę (SVG 1.1 § 13.2), więc rysowanie cieniowania w przycięciu
// do kształtu daje ten sam obraz co wzorzec, a nie zależy od odczytu macierzy wzorca przez
// przeglądarkę PDF (zob. internal/goweasyprint/pdf/placement.go). fill-opacity działa na
// wypełnienie serwerem farby jak na kolor (SVG 2 § 13.4); w źródle wzorzec je pomijał.
func (gr gradient) directFill(node *svgNode, opacity Fl, dims drawingDims) func(dst backend.Canvas) {
	if len(gr.colors) < 2 {
		return nil
	}
	laidOutGradient, mt, _, _, ok := gr.layout(node, dims, false)
	if !ok || laidOutGradient.Kind == "solid" {
		return nil
	}
	return func(dst backend.Canvas) {
		dst.State().Transform(mt)
		dst.State().SetAlpha(opacity, false)
		dst.DrawGradient(laidOutGradient, dims.concreteWidth, dims.concreteHeight)
	}
}

// pattern is a container for shapes to be used as
// fill or stroke color
type pattern struct {
	svgNode

	isUnitsUserSpace   bool // patternUnits
	isContentUnitsBBox bool // patternContentUnits
}

func newPattern(node *cascadedNode, children []*svgNode) (out pattern, err error) {
	out.children = children
	out.isUnitsUserSpace = node.attrs["patternUnits"] == "userSpaceOnUse"
	out.isContentUnitsBBox = node.attrs["patternContentUnits"] == "objectBoundingBox"

	err = node.attrs.parseCommonAttributes(&out.attributes)
	if err != nil {
		return out, fmt.Errorf("parsing pattern element: %s", err)
	}

	return out, nil
}

func (pt pattern) paint(dst backend.Canvas, node *svgNode, opacity Fl, dims drawingDims, textContext text.TextLayoutContext, stroke bool) bool {
	bbox, ok := node.resolveBoundingBox(dims, stroke)
	if !ok {
		return false
	}

	mat := matrix.Translation(bbox.X, bbox.Y)

	var patternWidth, patternHeight Fl
	if pt.isUnitsUserSpace {
		// gopdfgo: przy patternUnits="userSpaceOnUse" kafelki zaczynają się w punkcie (x, y) układu
		// użytkownika (SVG 2 § 14.3.3), a nie w rogu ramki elementu; źródło przesuwało je o róg ramki
		// (z obrysem), więc wzór zależał od położenia i grubości obrysu
		x, y := dims.point(pt.x, pt.y)
		mat = matrix.Translation(x, y)
		patternWidth = pt.width.Resolve(dims.fontSize, 1)
		patternHeight = pt.height.Resolve(dims.fontSize, 1)
	} else {
		width, height := bbox.Width, bbox.Height

		if pt.width.V == 0 {
			pt.width = Value{U: Px, V: 1}
		}
		if pt.height.V == 0 {
			pt.height = Value{U: Px, V: 1}
		}
		patternWidth = pt.width.Resolve(dims.fontSize, 1) * width
		patternHeight = pt.height.Resolve(dims.fontSize, 1) * height

		if pt.viewbox == nil {
			pt.box.width = Value{U: Px, V: patternWidth}
			pt.box.height = Value{U: Px, V: patternHeight}
			if pt.isContentUnitsBBox {
				pt.transforms = []transform{{kind: scale, args: [6]Value{
					{U: Px, V: width}, {U: Px, V: height},
				}}}
			}
		}
	}

	// Fail if pattern has an invalid size
	if patternWidth == 0 || patternHeight == 0 {
		return false
	}

	tr := aggregateTransforms(pt.transforms, dims.fontSize, dims.innerDiagonal)
	mat.RightMultBy(tr)

	// draw the pattern content on the temporary target
	pat := dst.NewGroup(0, 0, patternWidth, patternHeight)
	pat.State().SetColorRgba(parser.RGBA{A: opacity}, false)
	patSVG := SVGImage{root: &pt.svgNode}
	patSVG.Draw(pat, patternWidth, patternHeight, textContext)

	// apply the pattern
	dst.State().SetColorPattern(pat, patternWidth, patternHeight, mat, stroke)

	return true
}
