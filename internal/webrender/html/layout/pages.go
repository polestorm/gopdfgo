package layout

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	pr "github.com/polestorm/gopdfgo/internal/webrender/css/properties"
	bo "github.com/polestorm/gopdfgo/internal/webrender/html/boxes"
	"github.com/polestorm/gopdfgo/internal/webrender/html/tree"
	"github.com/polestorm/gopdfgo/internal/webrender/logger"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
)

// Layout for pages and CSS3 margin boxes.

type contentSizer interface {
	minContentSize() pr.Float
	maxContentSize() pr.Float
}

type orientedBoxITF interface {
	baseBox() *orientedBox
	restoreBoxAttributes()
}

type orientedBox struct {
	// abstract, must be implemented by subclasses
	contentSizer

	context                 *layoutContext
	box                     Box // either *bo.PageBox or *bo.MarginBox
	marginA, marginB, inner pr.MaybeFloat
	paddingPlusBorder       pr.Float
}

func (o *orientedBox) baseBox() *orientedBox {
	return o
}

func (o orientedBox) sugar() pr.Float {
	return o.paddingPlusBorder + o.marginA.V() + o.marginB.V()
}

func (o orientedBox) outer() pr.Float {
	return o.sugar() + o.inner.V()
}

// gopdfgo: pole dostaje dokładnie wyliczony rozmiar zewnętrzny. W źródle (jak w WeasyPrint) rozmiar
// wewnętrzny był przycinany do przedziału od min-content do max-content, więc pole o szerokości auto
// kurczyło się do własnej treści; CSS Page 3 § 5.3 (Page-Margin Box Layout) takiego przycięcia nie zna.
func (o *orientedBox) setOuter(newOuterWidth pr.Float) {
	o.inner = max(newOuterWidth-o.sugar(), 0)
}

func (o orientedBox) outerMinContentSize() pr.Float {
	if o.inner == pr.AutoF {
		return o.sugar() + o.minContentSize()
	}
	return o.sugar() + o.inner.V()
}

func (o orientedBox) outerMaxContentSize() pr.Float {
	if o.inner == pr.AutoF {
		return o.sugar() + o.maxContentSize()
	}
	return o.sugar() + o.inner.V()
}

type verticalBox struct {
	content pr.MaybeFloat // gopdfgo: wysokość treści, liczona raz
	orientedBox
}

func newVerticalBox(context *layoutContext, box Box) *verticalBox {
	self := new(verticalBox)
	self.context = context
	self.box = box
	// Inner dimension: that of the content area, as opposed to the
	// outer dimension: that of the margin area.
	box_ := box.Box()
	self.inner = box_.Height
	self.marginA = box_.MarginTop
	self.marginB = box_.MarginBottom
	self.paddingPlusBorder = box_.PaddingTop.V() + box_.PaddingBottom.V() +
		box_.BorderTopWidth.V() + box_.BorderBottomWidth.V()
	self.orientedBox.contentSizer = self
	// gopdfgo: height: min-content, max-content i fit-content pola marginesowego to wysokość jego treści
	// (CSS Sizing 3 § 2.1); źródło czytało je jak auto, więc pole rozciągało się na cały margines strony.
	if marginBox, ok := box.(*bo.MarginBox); ok && marginBox.IsGenerated && box_.Width != pr.AutoF &&
		box_.Style.GetHeight().Intrinsic != pr.IntrinsicNone {
		self.inner = self.contentSize()
	}
	return self
}

func (vb *verticalBox) restoreBoxAttributes() {
	box := vb.box.Box()
	box.Height = vb.inner
	box.MarginTop = vb.marginA
	box.MarginBottom = vb.marginB
}

// gopdfgo: wysokość min-content i max-content pola marginesu to wysokość jego treści ułożonej
// w ustalonej już szerokości (CSS Page 3 § 5.3.2.4 stosuje do wysokości te same reguły co do
// szerokości). Źródło zwracało 0 i 1e6, więc pola z lewej i z prawej strony dzieliły krawędź po
// równo, niezależnie od treści.
func (vb *verticalBox) contentSize() pr.Float {
	if vb.content != nil {
		return vb.content.V()
	}
	vb.content = pr.Float(0)
	if marginBox, ok := vb.box.(*bo.MarginBox); ok && marginBox.IsGenerated && marginBox.Width != pr.AutoF {
		probe := bo.Deepcopy(vb.box)
		fields := probe.Box()
		fields.Height = pr.AutoF
		fields.MarginTop, fields.MarginBottom = pr.Float(0), pr.Float(0)
		if fields.MarginLeft == pr.AutoF {
			fields.MarginLeft = pr.Float(0)
		}
		if fields.MarginRight == pr.AutoF {
			fields.MarginRight = pr.Float(0)
		}
		var positioned []*AbsolutePlaceholder
		laidOut, _, _ := blockContainerLayout(vb.context, probe, -pr.Inf, nil, true,
			&positioned, &positioned, new([]pr.Float), false, -1)
		if height, ok := laidOut.Box().Height.(pr.Float); ok {
			vb.content = height
		}
	}
	return vb.content.V()
}

func (vb *verticalBox) minContentSize() pr.Float { return vb.contentSize() }

func (vb *verticalBox) maxContentSize() pr.Float { return vb.contentSize() }

type horizontalBox struct {
	_minContentSize, _maxContentSize pr.MaybeFloat
	orientedBox
}

func newHorizontalBox(context *layoutContext, box Box) *horizontalBox {
	self := new(horizontalBox)
	self.context = context
	self.box = box
	box_ := box.Box()
	self.inner = box_.Width
	self.marginA = box_.MarginLeft
	self.marginB = box_.MarginRight
	self.paddingPlusBorder = box_.PaddingLeft.V() + box_.PaddingRight.V() +
		box_.BorderLeftWidth.V() + box_.BorderRightWidth.V()
	self.orientedBox.contentSizer = self
	return self
}

func (hb *horizontalBox) restoreBoxAttributes() {
	box := hb.box.Box()
	box.Width = hb.inner
	box.MarginLeft = hb.marginA
	box.MarginRight = hb.marginB
}

func (hb *horizontalBox) minContentSize() pr.Float {
	if hb._minContentSize == nil {
		hb._minContentSize = minContentWidth(hb.context, hb.box, false)
	}
	return hb._minContentSize.V()
}

func (hb *horizontalBox) maxContentSize() pr.Float {
	if hb._maxContentSize == nil {
		hb._maxContentSize = maxContentWidth(hb.context, hb.box, false)
	}
	return hb._maxContentSize.V()
}

func countAuto(v1, v2, v3 pr.MaybeFloat) int {
	out := 0
	if v1 == pr.AutoF {
		out++
	}
	if v2 == pr.AutoF {
		out++
	}
	if v3 == pr.AutoF {
		out++
	}
	return out
}

// Compute and set a margin box fixed dimension on “box“.
//
// Described in: https://drafts.csswg.org/css-page-3/#margin-constraints
//
//   - box: The margin box to work on
//   - outer: The target outer dimension (value of a page margin)
//   - vertical: true to set height, margin-top and margin-bottom; false for width,
//     margin-left and margin-right
//   - topOrLeft: true if the margin box in if the top half (for vertical==true) or
//     left half (for vertical==false) of the page.
//     This determines which margin should be "auto" if the values are
//     over-constrained. (Rule 3 of the algorithm.)
func computeFixedDimension(context *layoutContext, box_ *bo.MarginBox, outer pr.Float, vertical, topOrLeft bool) {
	var boxOriented orientedBoxITF
	if vertical {
		boxOriented = newVerticalBox(context, box_)
	} else {
		boxOriented = newHorizontalBox(context, box_)
	}
	box := boxOriented.baseBox()

	// Rule 2
	total := box.paddingPlusBorder
	for _, value := range [3]pr.MaybeFloat{box.marginA, box.marginB, box.inner} {
		if value != pr.AutoF {
			total += value.V()
		}
	}
	if total > outer {
		if box.marginA == pr.AutoF {
			box.marginA = pr.Float(0)
		}
		if box.marginB == pr.AutoF {
			box.marginB = pr.Float(0)
		}
		if box.inner == pr.AutoF {
			// XXX this is not in the spec, but without it box.inner
			// would end up with a negative value.
			// Instead, this will trigger rule 3 below.
			// https://lists.w3.org/Archives/Public/www-style/2012Jul/0006.html
			box.inner = pr.Float(0)
		}
	}
	// Rule 3
	if countAuto(box.marginA, box.marginB, box.inner) == 0 {
		// Over-constrained
		if topOrLeft {
			box.marginA = pr.AutoF
		} else {
			box.marginB = pr.AutoF
		}
	}
	// Rule 4
	if countAuto(box.marginA, box.marginB, box.inner) == 1 {
		if box.inner == pr.AutoF {
			box.inner = outer - box.paddingPlusBorder - box.marginA.V() - box.marginB.V()
		} else if box.marginA == pr.AutoF {
			box.marginA = outer - box.paddingPlusBorder - box.marginB.V() - box.inner.V()
		} else if box.marginB == pr.AutoF {
			box.marginB = outer - box.paddingPlusBorder - box.marginA.V() - box.inner.V()
		}
	}
	// Rule 5
	if box.inner == pr.AutoF {
		if box.marginA == pr.AutoF {
			box.marginA = pr.Float(0)
		}
		if box.marginB == pr.AutoF {
			box.marginB = pr.Float(0)
		}
		box.inner = outer - box.paddingPlusBorder - box.marginA.V() - box.marginB.V()
	}
	// Rule 6
	if box.marginA == pr.AutoF && box.marginB == pr.AutoF {
		v := (outer - box.paddingPlusBorder - box.inner.V()) / 2
		box.marginA = v
		box.marginB = v
	}

	if countAuto(box.marginA, box.marginB, box.inner) > 0 {
		panic(fmt.Sprintf("unexpected auto value in %v", box))
	}

	boxOriented.restoreBoxAttributes()
}

// Compute and set a margin box fixed dimension on “box“
//
// Described in: https://drafts.csswg.org/css-page-3/#margin-dimension
//
//   - sideBoxes: Three boxes on a same side (as opposed to a corner.)
//     A list of:
//
//     -- A @*-left or @*-top margin box
//     -- A @*-center or @*-middle margin box
//     -- A @*-right or @*-bottom margin box
//
//   - vertical:
//     true to set height, margin-top and margin-bottom; false for width,
//     margin-left and margin-right
//
//   - availableSize:
//     The distance between the page box’s left right border edges
func computeVariableDimension(context *layoutContext, sideBoxes_ [3]*bo.MarginBox, vertical bool, availableSize pr.Float) {
	var sideBoxes [3]orientedBoxITF
	for i, box_ := range sideBoxes_ {
		if vertical {
			sideBoxes[i] = newVerticalBox(context, box_)
		} else {
			sideBoxes[i] = newHorizontalBox(context, box_)
		}
	}
	boxA, boxB, boxC := sideBoxes[0].baseBox(), sideBoxes[1].baseBox(), sideBoxes[2].baseBox()
	// gopdfgo: rozdział miejsca (flex-fit, CSS Page 3 § 5.3.2.3) działa na rozmiarach zewnętrznych:
	// pudełko dostaje swój zewnętrzny rozmiar max-content albo min-content i udział w wolnym miejscu.
	// Źródło podawało do setOuter rozmiar samej treści, więc pole z marginesem, obramowaniem albo
	// odstępem wewnętrznym wychodziło za wąskie, a suma pól nie wypełniała krawędzi strony.

	for _, box_ := range sideBoxes {
		box := box_.baseBox()
		if box.marginA == pr.AutoF {
			box.marginA = pr.Float(0)
		}
		if box.marginB == pr.AutoF {
			box.marginB = pr.Float(0)
		}
	}

	if !boxB.box.(*bo.MarginBox).IsGenerated {
		// Non-generated boxes get zero for every box-model property
		if boxB.inner.V() != 0 {
			panic(fmt.Sprintf("expected boxB.inner == 0, got %v", boxB.inner))
		}
		if boxA.inner == pr.AutoF && boxC.inner == pr.AutoF {
			// A and C both have 'width: auto'
			outerA, outerC := flexFitPair(availableSize,
				boxA.outerMinContentSize(), boxA.outerMaxContentSize(),
				boxC.outerMinContentSize(), boxC.outerMaxContentSize(), 1, 1)
			boxA.setOuter(outerA)
			boxC.setOuter(outerC)
		} else {
			// only one box has 'width: auto'
			if boxA.inner == pr.AutoF {
				boxA.setOuter(availableSize - boxC.outer())
			} else if boxC.inner == pr.AutoF {
				boxC.setOuter(availableSize - boxA.outer())
			}
		}
	} else {
		if boxB.inner == pr.AutoF {
			// gopdfgo: szerokość B rozwiązujemy osobno względem podwojonego A i podwojonego C i bierzemy
			// mniejszą, czyli tę, przy której podwojone pole boczne wychodzi większe (CSS Page 3 § 5.3.2.2:
			// „AC is double the maximum of A and C”; tak samo Chromium i testy WPT margin-boxes/dimensions-*).
			// Źródło składało AC z największego min-content i największego max-content obu pól osobno,
			// a pole boczne o ustalonej szerokości liczyło jak pole auto, więc B wychodziło za wąskie albo
			// za szerokie. Gdy wszystkie współczynniki są zerowe, AC (podwojone pole) dostaje współczynnik 2,
			// a B współczynnik 1: trzy puste pola dzielą krawędź po równo (dimensions-010).
			outerB := pr.Inf
			for _, side := range [2]*orientedBox{boxA, boxC} {
				var candidate pr.Float
				if side.inner == pr.AutoF {
					candidate, _ = flexFitPair(availableSize,
						boxB.outerMinContentSize(), boxB.outerMaxContentSize(),
						2*side.outerMinContentSize(), 2*side.outerMaxContentSize(), 1, 2)
				} else {
					candidate = availableSize - 2*side.outer()
				}
				outerB = min(outerB, candidate)
			}
			boxB.setOuter(outerB)
		}
		if boxA.inner == pr.AutoF {
			boxA.setOuter((availableSize - boxB.outer()) / 2)
		}
		if boxC.inner == pr.AutoF {
			boxC.setOuter((availableSize - boxB.outer()) / 2)
		}
	}

	// And, we’re done!
	if countAuto(boxA.inner, boxB.inner, boxC.inner) > 0 {
		panic("unexpected auto value")
	}

	// Set the actual attributes back.
	for _, box := range sideBoxes {
		box.restoreBoxAttributes()
	}
}

// flexFitPair dzieli dostępne miejsce między dwa pola o szerokości auto według CSS Page 3 § 5.3.2.2
// i zwraca ich rozmiary zewnętrzne. fallbackA i fallbackB to współczynniki używane, gdy suma
// współczynników wynosi zero (norma: „both flex factors are assumed to be 1”).
//
// gopdfgo: źródło przy zerowej sumie dzieliło przez 1 i zostawiało współczynniki zerowe, więc puste
// pola nie dostawały wolnego miejsca i krawędź strony zostawała niewypełniona.
func flexFitPair(available, minA, maxA, minB, maxB, fallbackA, fallbackB pr.Float) (pr.Float, pr.Float) {
	baseA, baseB := minA, minB
	var factorA, factorB pr.Float
	switch {
	case available > maxA+maxB:
		baseA, baseB = maxA, maxB
		factorA, factorB = maxA, maxB
	case available > minA+minB:
		factorA, factorB = maxA-minA, maxB-minB
	default:
		factorA, factorB = minA, minB
	}
	if factorA+factorB == 0 {
		factorA, factorB = fallbackA, fallbackB
	}
	flexSpace := available - baseA - baseB
	sum := factorA + factorB
	return baseA + flexSpace*factorA/sum, baseB + flexSpace*factorB/sum
}

// updatePageCounters stosuje counter-reset, counter-set i counter-increment z kontekstu strony.
//
// gopdfgo: counter-reset strony nadający wartość licznikowi dokumentu (założonemu na elemencie
// głównym) obowiązuje tylko na tej stronie i w jej polach marginesowych: zasłania licznik dokumentu
// (counters() daje jedną wartość), a na następnej stronie znów widać licznik dokumentu z jego wartością
// (CSS Page 3 § 4.3; test WPT margin-boxes/content-012, zgodnie z Chromium). Liczniki założone
// w samym kontekście strony (np. page) trwają na kolejnych stronach. W źródle counter-reset strony
// podmieniał licznik dokumentu na stałe.
//
// Stos zakresów stanu strony: 0 to liczniki elementu głównego (i pages), 1 to liczniki kontekstu strony,
// 2 (tylko po takim counter-reset) to nazwy liczników zasłoniętych na bieżącej stronie. Zasłonięte
// wartości czekają w CounterValues pod kluczem z przedrostkiem hiddenPageCounter, którego żadna nazwa
// licznika z arkusza nie może mieć.
func updatePageCounters(pageState *tree.PageState, style pr.ElementStyle) {
	if len(pageState.CounterScopes) > 2 {
		for name := range pageState.CounterScopes[2] {
			pageState.CounterValues[name] = pageState.CounterValues[hiddenPageCounter+name]
			delete(pageState.CounterValues, hiddenPageCounter+name)
		}
		pageState.CounterScopes = pageState.CounterScopes[:2]
	}
	if len(pageState.CounterScopes) == 1 {
		pageState.CounterScopes = append(pageState.CounterScopes, utils.NewSet())
	}
	nested := bo.UpdateCounters(pageState, style)
	if len(nested) == 0 {
		return
	}
	hidden := utils.NewSet()
	for _, name := range nested {
		values := pageState.CounterValues[name]
		if hidden.Has(name) || len(values) < 2 {
			continue
		}
		hidden.Add(name)
		pageState.CounterValues[hiddenPageCounter+name] = append([]int{}, values[:len(values)-1]...)
		pageState.CounterValues[name] = values[len(values)-1:]
	}
	pageState.CounterScopes = append(pageState.CounterScopes, hidden)
}

// hiddenPageCounter poprzedza w stanie strony nazwy liczników dokumentu zasłoniętych na bieżącej stronie.
const hiddenPageCounter = "\x00page-hidden:"

// Drop "pages" counter from style in @page and @margin context.
// Ensure `counter-increment: page` for @page context if not otherwise
// manipulated by the style.
func standardizePageBasedCounters(style pr.ElementStyle, pseudoType string) {
	pageCounterTouched := false
	for _, propname := range [...]pr.KnownProp{pr.PCounterSet, pr.PCounterReset, pr.PCounterIncrement} {
		key := pr.PropKey{KnownProp: propname}
		prop := style.Get(key).(pr.SIntStrings)
		if prop.K == pr.Auto {
			style.Set(key, pr.SIntStrings{Values: pr.IntStrings{}})
			continue
		}
		var justifiedValues pr.IntStrings
		for _, v := range prop.Values {
			if v.String == "page" {
				pageCounterTouched = true
			}
			if v.String != "pages" {
				justifiedValues = append(justifiedValues, v)
			}
		}
		style.Set(key, pr.SIntStrings{Values: justifiedValues})
	}

	if pseudoType == "" && !pageCounterTouched {
		current := style.GetCounterIncrement()
		newInc := append(pr.IntStrings{{String: "page", Int: 1}}, current.Values...)
		style.SetCounterIncrement(pr.SIntStrings{Values: newInc})
	}
}

// marginBoxPaintOrder to domyślna kolejność rysowania pól marginesowych (CSS Page 3 § 3.1).
var marginBoxPaintOrder = [16]string{
	"@top-left-corner", "@top-left", "@top-center", "@top-right",
	"@top-right-corner", "@right-top", "@right-middle", "@right-bottom",
	"@bottom-right-corner", "@bottom-right", "@bottom-center", "@bottom-left",
	"@bottom-left-corner", "@left-bottom", "@left-middle", "@left-top",
}

// Yield laid-out margin boxes for this page.
// “state“ is the actual, up-to-date page-state from
// “context.pageMaker[context.currentPage]“.
func makeMarginBoxes(context *layoutContext, page *bo.PageBox, state tree.PageState) []Box {
	// This is a closure only to make calls shorter

	// Return a margin box with resolved percentages.
	// The margin box may still have "auto" values.
	// Return ``None`` if this margin box should not be generated.
	// :param atKeyword: which margin box to return, eg. "@top-left"
	// :param containingBlock: as expected by :func:`resolvePercentages`.
	makeBox := func(atKeyword string, containingBlock bo.MaybePoint) *bo.MarginBox {
		style := context.styleFor.Get(page.PageType, atKeyword)
		if style == nil {
			// doesn't affect counters
			style = tree.ComputedFromCascaded(nil, nil, page.Style, context)
		}
		standardizePageBasedCounters(style, atKeyword)
		box := bo.NewMarginBox(atKeyword, style)
		// Empty boxes should not be generated, but they may be needed for
		// the layout of their neighbors.
		// TODO: should be the computed value.
		ct := style.GetContent().String
		box.IsGenerated = !(ct == "normal" || ct == "inhibit" || ct == "none")
		// TODO: get actual counter values at the time of the last page break
		if box.IsGenerated {
			// @margins mustn't manipulate page-context counters
			marginState := state.Copy()
			// quoteDepth, counterValues, counterScopes = marginState
			// TODO: check this, probably useless
			// gopdfgo: counter-reset w polu marginesowym zastępuje licznik strony o tej samej nazwie,
			// zamiast zakładać licznik zagnieżdżony (counters() daje wtedy jedną wartość)
			replaced := utils.NewSet()
			for _, reset := range box.Style.GetCounterReset().Values {
				if len(marginState.CounterValues[reset.String]) != 0 {
					replaced.Add(reset.String)
				}
			}
			marginState.CounterScopes = append(marginState.CounterScopes, replaced)
			bo.UpdateCounters(&marginState, box.Style)
			box.Children = bo.ContentToBoxes(
				box.Style, box, marginState.QuoteDepth, marginState.CounterValues,
				context.resolver, &context.TargetCollector, context.counterStyle, context,
				page)
			bo.ProcessWhitespace(box, false)
			bo.ProcessTextTransform(box)
			box = bo.CreateAnonymousBox(box).(*bo.MarginBox) // type stable
		}
		resolvePercentages(box, containingBlock)
		boxF := box.Box()
		// gopdfgo: procenty w marginesach i odstępach górnych i dolnych pola marginesowego odnoszą się
		// do wysokości bloku zawierającego (CSS Page 3 § 6: „for top and bottom values, percentages
		// are relative to the height of the containing block”). Źródło liczyło je jak w CSS 2 od szerokości.
		if cbHeight, ok := containingBlock[1].(pr.Float); ok {
			boxF.MarginTop = resolveOnePercentage(style.GetMarginTop(), pr.PMarginTop, cbHeight)
			boxF.MarginBottom = resolveOnePercentage(style.GetMarginBottom(), pr.PMarginBottom, cbHeight)
			boxF.PaddingTop = resolveOnePercentage(style.GetPaddingTop(), pr.PPaddingTop, cbHeight)
			boxF.PaddingBottom = resolveOnePercentage(style.GetPaddingBottom(), pr.PPaddingBottom, cbHeight)
		}
		// gopdfgo: width: min-content, max-content i fit-content dają szerokość treści (CSS Sizing 3 § 2.1;
		// CSS Page 3 § 5.3 opiera rozmiary pól na min-content i max-content); źródło czytało je jak auto.
		if box.IsGenerated {
			resolveIntrinsicSizes(context, box, containingBlock[0])
		}
		if !box.IsGenerated {
			boxF.Width = pr.Float(0)
			boxF.Height = pr.Float(0)
			for _, side := range [4]bo.Side{bo.STop, bo.SRight, bo.SBottom, bo.SLeft} {
				boxF.ResetSpacing(side)
			}
		}
		return box
	}

	marginTop := page.MarginTop.V()
	marginBottom := page.MarginBottom
	marginLeft := page.MarginLeft.V()
	marginRight := page.MarginRight
	maxBoxWidth := page.BorderWidth()
	maxBoxHeight := page.BorderHeight()

	// bottom right corner of the border box
	pageEndX := marginLeft + maxBoxWidth
	pageEndY := marginTop + maxBoxHeight

	// Margin box dimensions, described in
	// https://drafts.csswg.org/csswg/css3-page/#margin-box-dimensions
	var generatedBoxes []*bo.MarginBox
	prefixs := [4]string{"top", "bottom", "left", "right"}
	verticals := [4]bool{false, false, true, true}
	containingBlocks := [4]bo.MaybePoint{
		{maxBoxWidth, marginTop},
		{maxBoxWidth, marginBottom},
		{marginLeft, maxBoxHeight},
		{marginRight, maxBoxHeight},
	}
	positionXs := [4]pr.Float{marginLeft, marginLeft, 0, pageEndX}
	positionYs := [4]pr.Float{0, pageEndY, marginTop, marginTop}

	for i := range prefixs {
		prefix, vertical, containingBlock, positionX, positionY := prefixs[i], verticals[i], containingBlocks[i], positionXs[i], positionYs[i]

		suffixes := [3]string{"left", "center", "right"}
		variableOuter, fixedOuter := containingBlock[0], containingBlock[1]
		if vertical {
			suffixes = [3]string{"top", "middle", "bottom"}
			fixedOuter, variableOuter = containingBlock[0], containingBlock[1]
		}
		var sideBoxes [3]*bo.MarginBox
		anyIsGenerated := false
		for i, suffix := range suffixes {
			sideBoxes[i] = makeBox(fmt.Sprintf("@%s-%s", prefix, suffix), containingBlock)
			if sideBoxes[i].IsGenerated {
				anyIsGenerated = true
			}
		}

		if !anyIsGenerated {
			continue
		}
		if vertical {
			// gopdfgo: szerokość pól z lewej i z prawej strony ustalamy przed wysokością, bo wysokość
			// treści zależy od szerokości
			for _, box := range sideBoxes {
				if box.IsGenerated {
					computeFixedDimension(context, box, fixedOuter.V(), false, prefix == "left")
				}
			}
		}
		// We need the three boxes together for the variable dimension:
		computeVariableDimension(context, sideBoxes, vertical, variableOuter.V())
		offsets := [...]pr.Float{0, 0.5, 1}
		for i := range sideBoxes {
			box, offset := sideBoxes[i], offsets[i]
			if !box.IsGenerated {
				continue
			}
			box.PositionY = positionY
			box.PositionX = positionX
			if vertical {
				box.PositionY += offset * (variableOuter.V() - box.MarginHeight())
			} else {
				box.PositionX += offset * (variableOuter.V() - box.MarginWidth())
			}
			if !vertical {
				computeFixedDimension(context, box, fixedOuter.V(), true, prefix == "top")
			}
			generatedBoxes = append(generatedBoxes, box)
		}
	}

	atKeywords := [4]string{"@top-left-corner", "@top-right-corner", "@bottom-left-corner", "@bottom-right-corner"}
	cbWidths := [4]pr.MaybeFloat{marginLeft, marginRight, marginLeft, marginRight}
	cbHeights := [4]pr.MaybeFloat{marginTop, marginTop, marginBottom, marginBottom}
	positionXs = [4]pr.Float{0, pageEndX, 0, pageEndX}
	positionYs = [4]pr.Float{0, 0, pageEndY, pageEndY}
	// Corner boxes
	for i := range atKeywords {
		atKeyword, cbWidth, cbHeight, positionX, positionY := atKeywords[i], cbWidths[i], cbHeights[i], positionXs[i], positionYs[i]
		box := makeBox(atKeyword, bo.MaybePoint{cbWidth, cbHeight})
		if !box.IsGenerated {
			continue
		}
		box.PositionX = positionX
		box.PositionY = positionY
		// gopdfgo: najpierw szerokość, bo wysokość treści (height: fit-content itp.) zależy od szerokości
		computeFixedDimension(context, box, cbWidth.V(), false, strings.Contains(atKeyword, "left"))
		computeFixedDimension(context, box, cbHeight.V(), true, strings.Contains(atKeyword, "top"))
		generatedBoxes = append(generatedBoxes, box)
	}

	// gopdfgo: domyślna kolejność rysowania pól zaczyna się od @top-left-corner i idzie zgodnie z ruchem
	// wskazówek zegara (CSS Page 3 § 3.1); źródło dawało kolejno krawędzie górną, dolną, lewą, prawą
	// i na końcu narożniki.
	slices.SortStableFunc(generatedBoxes, func(a, b *bo.MarginBox) int {
		return slices.Index(marginBoxPaintOrder[:], a.AtKeyword) - slices.Index(marginBoxPaintOrder[:], b.AtKeyword)
	})
	out := make([]Box, len(generatedBoxes))
	for i, box := range generatedBoxes {
		out[i] = marginBoxContentLayout(context, box)
	}
	return out
}

// Layout a margin box’s content once the box has dimensions.
func marginBoxContentLayout(context *layoutContext, mBox *bo.MarginBox) Box {
	var positionedBoxes []*AbsolutePlaceholder
	newBox_, tmp, _ := blockContainerLayout(context, mBox, -pr.Inf, nil, true,
		&positionedBoxes, &positionedBoxes, new([]pr.Float), false, -1)

	if tmp.resumeAt != nil {
		panic(fmt.Sprintf("resumeAt should be nil, got %v", tmp.resumeAt))
	}

	for _, absBox := range positionedBoxes {
		absoluteLayout(context, absBox, mBox, &positionedBoxes, 0, nil)
	}

	box := newBox_.Box()
	verticalAlign := box.Style.GetVerticalAlign()
	// Every other value is read as "top", ie. no change.
	if L := len(box.Children); (verticalAlign.Tag == pr.Middle || verticalAlign.Tag == pr.Bottom) && L != 0 {
		firstChild := box.Children[0]
		lastChild := box.Children[L-1].Box()
		top := firstChild.Box().PositionY
		// Not always exact because floating point errors
		// assert top == box.contentBoxY()
		bottom := lastChild.PositionY + lastChild.MarginHeight()
		contentHeight := bottom - top
		offset := box.Height.V() - contentHeight
		if verticalAlign.Tag == pr.Middle {
			offset /= 2
		}
		for _, child := range box.Children {
			child.Translate(0, offset, false)
		}
	}
	return newBox_
}

// Take a :class:`OrientedBox` object and set either width, margin-left
// and margin-right; or height, margin-top and margin-bottom.
// "The width and horizontal margins of the page box are then calculated
//
//	exactly as for a non-replaced block element := range normal flow. The height
//	and vertical margins of the page box are calculated analogously (instead
//	of using the block height formulas). In both cases if the values are
//	over-constrained, instead of ignoring any margins, the containing block
//	is resized to coincide with the margin edges of the page box."
//
// https://drafts.csswg.org/csswg/css3-page/#page-box-page-rule
// https://www.w3.org/TR/CSS21/visudet.html#blockwidth
func pageWidthOrHeight(box_ orientedBoxITF, containingBlockSize pr.Float) {
	box := box_.baseBox()
	remaining := containingBlockSize - box.paddingPlusBorder
	if box.inner == pr.AutoF {
		if box.marginA == pr.AutoF {
			box.marginA = pr.Float(0)
		}
		if box.marginB == pr.AutoF {
			box.marginB = pr.Float(0)
		}
		box.inner = remaining - box.marginA.V() - box.marginB.V()
	} else if box.marginA == pr.AutoF && box.marginB == pr.AutoF {
		box.marginA = (remaining - box.inner.V()) / 2
		box.marginB = box.marginA
	} else if box.marginA == pr.AutoF {
		box.marginA = remaining - box.inner.V() - box.marginB.V()
	} else if box.marginB == pr.AutoF {
		box.marginB = remaining - box.inner.V() - box.marginA.V()
	}
	box_.restoreBoxAttributes()
}

var (
	pageWidth  = handleMinMaxWidth(pageWidth_)
	pageHeight = handleMinMaxHeight(pageHeight_)
)

// @handleMinMaxWidth
// containingBlock must be block
func pageWidth_(box Box, context *layoutContext, containingBlock containingBlock) (bool, pr.Float) {
	pageWidthOrHeight(newHorizontalBox(context, box), containingBlock.(block).Width)
	return false, 0
}

// @handleMinMaxHeight
// containingBlock must be block
func pageHeight_(box Box, context *layoutContext, containingBlock containingBlock) (bool, pr.Float) {
	pageWidthOrHeight(newVerticalBox(context, box), containingBlock.(block).Height)
	return false, 0
}

// Take just enough content from the beginning to fill one page.
//
// Return “(page, finished)“. “page“ is a laid out PageBox object
// and “resumeAt“ indicates where in the document to start the next page,
// or is “None“ if this was the last page.
//
// pageNumber: integer, start at 1 for the first page
// resumeAt: as returned by “makePage()“ for the previous page,
//
//	or ``None`` for the first page.
func (context *layoutContext) makePage(rootBox bo.BlockLevelBoxITF, pageType utils.PageElement, resumeAt tree.ResumeStack,
	pageNumber int, pageState *tree.PageState,
) (*bo.PageBox, tree.ResumeStack, tree.PageBreak) {
	style := context.styleFor.Get(pageType, "")

	// Propagated from the root or <body>.
	style.SetOverflow(pr.String(rootBox.Box().ViewportOverflow))
	// overflow elementu głównego przeniesione na obszar strony: treść poza nim jest przycinana
	context.viewportClips = rootBox.Box().ViewportOverflow != "" && rootBox.Box().ViewportOverflow != "visible"
	page := bo.NewPageBox(pageType, style)

	deviceSize_ := page.Style.GetSize()
	cbWidth, cbHeight := deviceSize_[0].Value, deviceSize_[1].Value
	resolvePercentages(page, bo.MaybePoint{cbWidth, cbHeight})

	page.PositionX = 0
	page.PositionY = 0
	pageWidth(page, context, block{Width: cbWidth})
	pageHeight(page, context, block{Height: cbHeight})
	if !context.behavior.ExactLengths {
		// gopdfgo: jak Chromium (pomiar Chrome 157, 2026-11-19; ADR 0021, przełącznik z ADR 0013): szerokość
		// i wysokość obszaru strony w górę do całych pikseli CSS, lewa krawędź do najbliższego piksela,
		// górna bez zmian. Prawy i dolny margines maleją o tyle, o ile urósł obszar. Pola marginesów
		// dostaną z powrotem dokładne wymiary (exactPageGeometry, layout.go).
		const eps = 1e-3 // 680,0000001 to wciąż 680
		w, h := page.Width.V(), page.Height.V()
		if context.exactPageGeometry == nil {
			context.exactPageGeometry = map[int][6]pr.Float{}
		}
		context.exactPageGeometry[pageNumber] = [6]pr.Float{w, h, page.MarginLeft.V(), page.MarginRight.V(), page.MarginBottom.V(), page.MarginTop.V()}
		cw, ch := pr.Float(math.Ceil(float64(w-eps))), pr.Float(math.Ceil(float64(h-eps)))
		if cw > w {
			page.Width = cw
			page.MarginRight = page.MarginRight.V() - (cw - w)
		}
		if ch > h {
			page.Height = ch
			page.MarginBottom = page.MarginBottom.V() - (ch - h)
		}
		ml := page.MarginLeft.V()
		if rl := pr.Float(math.Round(float64(ml))); rl != ml {
			page.MarginLeft = rl
			page.MarginRight = page.MarginRight.V() + (ml - rl)
		}
		// gopdfgo: górna krawędź też do najbliższego piksela (pomiar Chrome 157, 2026-11-21: początek
		// układu treści na stronie z margin-top 60.25px wypada na 60 px, z 60.5px i 16mm na 61 i 60 px)
		mt := page.MarginTop.V()
		if rt := pr.Float(math.Round(float64(mt))); rt != mt {
			page.MarginTop = rt
			page.MarginBottom = page.MarginBottom.V() + (mt - rt)
		}
	}
	if scale := context.contentScale; scale > 1 {
		// gopdfgo: treść układamy na powiększonym obszarze strony (ADR 0014); rozmiar z arkusza wraca
		// przed układem pól marginesów
		page.Width, page.Height = page.Width.V()*scale, page.Height.V()*scale
		if !context.behavior.ExactLengths {
			// gopdfgo: jak Chromium, szerokość powiększonego obszaru strony obcinamy w dół do całych pikseli;
			// wysokość i skala rysowania zostają dokładne (pomiar Chrome 157, 2026-11-22, bench/lw/m6.py
			// i m7.py: przy treści szerokiej na 450,1 px, 450,5 px i 450,9 px w obszarze strony 409 px
			// w wierszu mieści się 450 px plus 1/64 px, a 450,2 px już nie, choć pismo jest pomniejszone
			// w stosunku 409 : 450,9, a strona mieści 707 px treści, czyli 643 · 450,9 / 409). Blink zmienia
			// rozmiar widoku, który jest liczbą całkowitą. Bez tego wiersze tekstu w dokumencie
			// pomniejszonym miały do piksela więcej miejsca niż w Chromium (bench/realdocs rand-29).
			page.Width = pr.Float(math.Floor(float64(page.Width.V()) + 1e-3))
		}
	}

	rootBox.Box().PositionX = page.ContentBoxX()
	rootBox.Box().PositionY = page.ContentBoxY()
	context.pageBottom = rootBox.Box().PositionY + page.Height.V()
	context.pageHeight = page.Height.V()
	if context.behavior.Continuous {
		// gopdfgo: tryb ciągły (ADR 0017). Dół strony odsuwamy tak daleko, że nic się nie dzieli;
		// wysokość obszaru strony z arkusza zostaje podstawą procentów, jednostek vh i elementów
		// pozycjonowanych, a po układzie strona rośnie do dołu treści (zob. niżej).
		context.pageBottom = rootBox.Box().PositionY + continuousPageHeight
		context.pageHeight = continuousPageHeight
	}
	initialContainingBlock := page
	// gopdfgo: obszar strony zapamiętujemy dla bloku początkowego ciągnącego się przez strony (zob. icbFor);
	// fragmenty dołożone wcześniej przez tę stronę do stron poprzednich unieważniamy, bo powstaną od nowa
	area := pageArea{page.ContentBoxX(), page.ContentBoxY(), page.Width.V(), page.Height.V()}
	if pageNumber-1 < len(context.pageAreas) {
		context.pageAreas = context.pageAreas[:pageNumber-1]
	}
	for len(context.pageAreas) < pageNumber-1 { // strony nieznane: przyjmujemy obszar bieżącej
		context.pageAreas = append(context.pageAreas, area)
	}
	context.pageAreas = append(context.pageAreas, area)
	context.geometryPage = pageNumber
	delete(context.lateBoxes, pageNumber)

	footnoteAreaStyle := context.styleFor.Get(pageType, "@footnote")
	footnoteArea := bo.NewFootnoteAreaBox(page, footnoteAreaStyle)
	resolvePercentages(footnoteArea, bo.MaybePoint{page.Width, page.Height})
	footnoteArea.PositionX = page.ContentBoxX()
	footnoteArea.PositionY = context.pageBottom

	var previousResumeAt tree.ResumeStack
	if pageType.Blank {
		previousResumeAt = resumeAt
		rootBox = bo.CopyWithChildren(rootBox, nil).(bo.BlockLevelBoxITF) // CopyWithChildren is type stable
	}

	// https://www.w3.org/TR/css-display-4/#root
	if !(bo.BlockLevelT.IsInstance(rootBox)) {
		panic(fmt.Sprintf("expected BlockLevel, got %s", rootBox))
	}
	context.createBlockFormattingContext()
	context.currentPage = pageNumber
	context.currentPageFootnotes = nil
	context.currentFootnoteArea = footnoteArea

	reportedFootnotes := context.reportedFootnotes
	context.reportedFootnotes = nil

	for i, reportedFootnote := range reportedFootnotes {
		context.footnotes = append(context.footnotes, reportedFootnote)
		overflow := context.layoutFootnote(reportedFootnote)
		// gopdfgo: obszar przypisów bez max-height rośnie w górę bez ograniczeń; gdy z tym przypisem nie
		// mieści się w obszarze strony, ten i następne przechodzą dalej (jak przy przepełnieniu max-height).
		// W źródle kilka długich przypisów przeniesionych razem wychodziło nad górną krawędź strony.
		overflow = overflow || context.pageBottom < page.ContentBoxY()
		if overflow && i != 0 {
			context.reportFootnote(reportedFootnote)
			// gopdfgo: dalej przechodzą ten i wszystkie następne przeniesione przypisy (WeasyPrint:
			// reported_footnotes[i:]); źródło cięło context.reportedFootnotes, w którym jest już tylko ten
			// jeden, więc następne ginęły (i == 1) albo układ kończył się paniką (i > 1)
			context.reportedFootnotes = slices.Clone(reportedFootnotes[i:])
			break
		}
	}

	// Display out-of-flow boxes broken on the previous page.
	// TODO: we shouldn’t separate broken in-flow and out-of-flow layout.
	var (
		pageIsEmpty      = true
		adjoiningMargins []pr.Float
		positionedBoxes  []*AbsolutePlaceholder // Mixed absolute and fixed
		outOfFlowBoxes   []Box
		contextOutOfFlow = context.brokenOutOfFlow
	)
	context.brokenOutOfFlow = make(map[Box]brokenBox) // new map
	repushed := false                                 // gopdfgo: zob. niżej, przeniesiony element pływający
	// gopdfgo: wpisy tej strony z jej wcześniejszego układu (obieg paginacji, przebieg w ADR 0036) są
	// nieaktualne; zostawały, gdy strona ułożona od nowa nie dostała już przeniesionego elementu, i przepływ
	// pomijał wtedy ten element jako już ustawiony
	for box, onPage := range context.pushedFloatsPlaced {
		if onPage == pageNumber {
			delete(context.pushedFloatsPlaced, box)
		}
	}
	for _, v := range orderedBroken(contextOutOfFlow) {
		box, containingBlock := v.box, v.containingBlock
		if v.deferredPages > 0 {
			// pudełko pozycjonowane poniżej wcześniejszej strony: układamy je od nowa względem bloku
			// zawierającego przeniesionego na tę stronę; jeśli nadal leży poniżej tej strony, czeka dalej.
			// gopdfgo: przesunięcie liczymy z obszarów stron (zob. shiftedBlockFor), a blok początkowy
			// bierzemy z bieżącej strony (icbFor); źródło przesuwało o liczbę stron razy wysokość bieżącej.
			cbFor := func(j int) Box { return context.shiftedBlockFor(containingBlock, v.fromPage, j) }
			if v.icb {
				cbFor = func(j int) Box { return context.icbFor(page, j) }
			}
			placed, placedResumeAt := absoluteBoxLayout(context, box, cbFor(pageNumber), &positionedBoxes, 0, nil)
			if placed.Box().PositionY >= context.pageBottom {
				removePlaceholders(context, []Box{placed}, new([]*AbsolutePlaceholder), &positionedBoxes)
				context.setBrokenOutOfFlow(placed, brokenBox{box: box, containingBlock: containingBlock, deferredPages: v.deferredPages + 1, icb: v.icb})
				deferred := context.brokenOutOfFlow[placed]
				deferred.fromPage = v.fromPage // blok zawierający został w układzie tamtej strony
				context.brokenOutOfFlow[placed] = deferred
				continue
			}
			if top := placed.Box().PositionY; top < rootBox.Box().ContentBoxY()-0.01 {
				// pudełko zagnieżdżone, ułożone na wcześniejszej stronie, wypada na stronę między tamtą
				// a bieżącą: dokładamy je do strony już ułożonej
				f := top - (rootBox.Box().ContentBoxY() - context.pageOffset(pageNumber))
				if first := context.pageAt(f, pageNumber); first < pageNumber {
					removePlaceholders(context, []Box{placed}, new([]*AbsolutePlaceholder), &positionedBoxes)
					var reached bool
					placed, placedResumeAt, reached = context.layoutEarlierFragments(box, cbFor, first, pageNumber, &positionedBoxes)
					if !reached {
						continue
					}
				}
			}
			outOfFlowBoxes = append(outOfFlowBoxes, placed)
			pageIsEmpty = false
			if placedResumeAt != nil {
				context.setBrokenOutOfFlow(placed, brokenBox{box: box, containingBlock: cbFor(pageNumber), resumeAt: placedResumeAt, icb: v.icb})
			}
			continue
		}
		// gopdfgo: element pływający przeniesiony na tę stronę (pushFloat) to pudełko ze źródła; układamy jego
		// kopię. Element zastępowany (obraz) floatLayout układa w miejscu, więc ta strona pokazywała pudełko,
		// które późniejszy układ poprzedniej strony (następny obieg paginacji) przestawiał na jej dół; strona
		// wzięta z obiegu wcześniejszego miała wtedy obraz w złym miejscu.
		laidBox := box
		if v.pushed {
			laidBox = box.Copy()
		}
		laidBox.Box().PositionY = rootBox.Box().ContentBoxY()
		if previous, isPage := containingBlock.(*bo.PageBox); isPage {
			// gopdfgo: dalszy ciąg pudełka, którego blokiem zawierającym jest strona, układamy względem
			// bieżącej strony i przesuwamy w poziomie o różnicę lewych krawędzi obszarów stron (strony
			// nazwane i :left/:right mają różne marginesy, CSS Page 3 § 3). Źródło zostawiało blok
			// zawierający i położenie poziome ze strony, na której pudełko się zaczęło.
			laidBox.Box().PositionX += page.ContentBoxX() - previous.ContentBoxX()
			containingBlock = page
			if v.icb {
				containingBlock = context.icbFor(page, pageNumber)
			}
		}

		var (
			outOfFlowBox      Box
			outOfFlowResumeAt tree.ResumeStack
		)
		if box.Box().IsFloated() {
			if v.pushed { // gopdfgo: zob. layoutContext.canPushFloat
				context.pushedFloatsPlaced[box] = pageNumber
			}
			outOfFlowBox, outOfFlowResumeAt = floatLayout(context, laidBox, containingBlock.Box(),
				&positionedBoxes, &positionedBoxes, 0, v.resumeAt)
			// gopdfgo: przeniesiony element pływający, który nie mieści się także tutaj pod wcześniej
			// przeniesionymi, przechodzi dalej; za nim wszystkie następne (CSS 2.1 § 9.5.1, reguła 5)
			if v.pushed && len(outOfFlowBoxes) != 0 && (repushed || context.overflowsPage(0,
				outOfFlowBox.Box().BorderBoxY()+outOfFlowBox.Box().BorderHeight())) {
				removePlaceholders(context, []Box{outOfFlowBox}, &positionedBoxes, &positionedBoxes)
				context.removeExcludedShape(outOfFlowBox.Box())
				delete(context.pushedFloatsPlaced, box)
				v.pushedFrom = nil // rodzic został na wcześniejszej stronie (zob. dropStalePushedFloats)
				context.setBrokenOutOfFlow(box, v)
				repushed = true
				continue
			}
		} else {
			if !box.Box().IsAbsolutelyPositioned() {
				panic("internal error: box should be absolutely positioned")
			}
			outOfFlowBox, outOfFlowResumeAt = absoluteBoxLayout(context, box, containingBlock,
				&positionedBoxes, 0, v.resumeAt)
		}
		outOfFlowBoxes = append(outOfFlowBoxes, outOfFlowBox)
		pageIsEmpty = false
		if outOfFlowResumeAt != nil {
			context.setBrokenOutOfFlow(outOfFlowBox, brokenBox{box: box, containingBlock: containingBlock, resumeAt: outOfFlowResumeAt, icb: v.icb})
		}
	}

	// gopdfgo: strona z dalszym ciągiem pudełek poza przepływem albo czekająca na pudełko odłożone robi
	// postęp, choć miejsce wznowienia treści w przepływie się nie zmienia (zob. bezpiecznik w makeAllPages)
	context.outOfFlowProgress = !pageIsEmpty
	for _, v := range context.brokenOutOfFlow {
		if v.deferredPages > 0 {
			context.outOfFlowProgress = true
		}
	}

	// Display in-flow content.
	initialRootBox := rootBox
	initialResumeAt := resumeAt
	var tmp blockLayout
	if position := rootBox.Box().Style.GetPosition().String; (position == "absolute" || position == "fixed") && resumeAt == nil &&
		!rootBox.Box().IsFloated() {
		// gopdfgo: element główny pozycjonowany bezwzględnie jest układany jak każde pudełko pozycjonowane,
		// względem początkowego bloku zawierającego (CSS 2.1 § 10.1 pkt 4: gdy nie ma pozycjonowanego
		// przodka, blokiem zawierającym jest blok początkowy). Źródło ignorowało position na elemencie
		// głównym i rozciągało go na całą stronę.
		tmp.nextPage = tree.PageBreak{Break: "any"}
		placeholder := NewAbsolutePlaceholder(rootBox)
		absoluteLayout(context, placeholder, page, &positionedBoxes, 0, nil)
		if laidOut, ok := placeholder.AliasBox.(bo.BlockLevelBoxITF); ok {
			rootBox = laidOut
		}
	} else if rootBox.Box().IsFloated() && resumeAt == nil {
		// gopdfgo: element główny pływający jest układany jak element pływający w bloku początkowym:
		// szerokość dopasowana do treści i dosunięcie do wskazanej krawędzi (CSS 2.1 § 9.5, § 10.3.5;
		// test WPT float-root). Źródło rozciągało go na całą szerokość strony. Na kolejnych stronach
		// (wznowienie) zostaje układ blokowy.
		tmp.nextPage = tree.PageBreak{Break: "any"}
		var laidOut Box
		laidOut, tmp.resumeAt = floatLayout(context, rootBox, &initialContainingBlock.BoxFields, &positionedBoxes, &positionedBoxes, 0, nil)
		if laidOut, ok := laidOut.(bo.BlockLevelBoxITF); ok {
			rootBox = laidOut
		}
	} else if resumeAt == nil && rootMarginFillsPage(context, rootBox, initialContainingBlock) {
		// gopdfgo: górny margines elementu głównego wyższy niż obszar strony wypełnia tę stronę, a treść
		// zaczyna się na następnej, gdzie margines jest obcięty, bo przylega do zwykłego podziału strony
		// (CSS Break 3 § 5.2; test WPT css-break/root-margin-001). W źródle pierwszy wiersz był wymuszany
		// na tę stronę (strona pusta) daleko pod jej dolną krawędzią i ginął.
		empty := bo.CopyWithChildren(rootBox, nil).(bo.BlockLevelBoxITF)
		empty.Box().ForceFragmentation = true
		rootBox, tmp, _ = blockLevelLayout(context, empty, 0, nil,
			&initialContainingBlock.BoxFields, true, &positionedBoxes, &positionedBoxes, &adjoiningMargins, false, -1)
		tmp.resumeAt = tree.ResumeStack{0: nil}
	} else {
		// gopdfgo: strona, na której stoi już element pływający z poprzedniej, nie jest pusta: treść, która się
		// obok niego ani pod nim nie mieści, czeka na następną stronę (CSS Fragmentation 3 § 4.4). Źródło
		// uznawało taką stronę za pustą, więc pierwszy wiersz akapitu albo tabeli był wymuszany pod jej dolną
		// krawędzią i ginął. Pudełka pozycjonowane bezwzględnie nie zabierają miejsca treści, więc się nie liczą.
		floats := slices.ContainsFunc(outOfFlowBoxes, func(b Box) bool { return b.Box().IsFloated() })
		rootBox, tmp, _ = blockLevelLayout(context, rootBox, 0, resumeAt,
			&initialContainingBlock.BoxFields, !floats, &positionedBoxes, &positionedBoxes, &adjoiningMargins, false, -1)
		// gopdfgo: element główny z position: relative przesuwamy jak każde pudełko pozycjonowane
		// względnie (CSS 2.1 § 9.4.3), z procentami liczonymi od bloku początkowego. Źródło
		// pomijało przesunięcie elementu głównego.
		if rootBox != nil {
			relativePositioning(rootBox, bo.Point{initialContainingBlock.Width.V(), initialContainingBlock.Height.V()})
		}
	}
	resumeAt = tmp.resumeAt
	if rootBox == nil {
		// In-flow page rendering didn’t progress, only out-of-flow did. Render empty box
		// at skip_stack and force fragmentation to make the root box and its descendants
		// cover the whole page height.
		if pageIsEmpty {
			panic("expected empty page")
		}
		emptyRoot, emptyResumeAt := emptyFragment(initialRootBox, initialResumeAt)
		rootBox, _, _ = blockLevelLayout(
			context, emptyRoot.(bo.BlockLevelBoxITF), 0, emptyResumeAt, &initialContainingBlock.BoxFields,
			true, &positionedBoxes, &positionedBoxes, &adjoiningMargins, false, -1)
		resumeAt = initialResumeAt
	}

	rootBox.Box().Children = append(outOfFlowBoxes, rootBox.Box().Children...)
	context.dropStalePushedFloats(rootBox) // gopdfgo: zob. layoutContext.canPushFloat

	footnoteArea = bo.CreateAnonymousBox(bo.Deepcopy(footnoteArea)).(*bo.FootnoteAreaBox)
	tmpBox, _, _ := blockLevelLayout(
		context, footnoteArea, -pr.Inf, nil, &footnoteArea.Page.BoxFields,
		true, &positionedBoxes, &positionedBoxes, nil, false, -1)
	footnoteArea = tmpBox.(*bo.FootnoteAreaBox)
	footnoteArea.Translate(0, -footnoteArea.MarginHeight(), false)

	for _, placeholder := range positionedBoxes {
		if placeholder.Box().Style.GetPosition().String == "fixed" {
			page.FixedBoxes = append(page.FixedBoxes, placeholder.AliasBox) // page.FixedBox is empty before this loop
		}
	}
	for i := 0; i < len(positionedBoxes); i++ { // note that positionedBoxes may grow over the loop
		absoluteLayout(context, positionedBoxes[i], page, &positionedBoxes, 0, nil)
	}

	context.finishBlockFormattingContext(rootBox)

	if context.behavior.Continuous {
		// strona kończy się tam, gdzie treść, ale nie wyżej niż obszar strony z arkusza; gdy przewijanie
		// okna jest wyłączone (overflow elementu głównego albo body inne niż visible), strona nie rośnie
		bottom := page.ContentBoxY() + page.Height.V()
		if page.Style.GetOverflow() == "visible" {
			bottom = max(bottom, contentBottomEdge(rootBox))
		}
		footnoteArea.Translate(0, bottom-context.pageBottom, false)
		page.Height = bottom - page.ContentBoxY()
		context.pageBottom = bottom
	}

	page.Children = []Box{rootBox, footnoteArea}

	// Update page counter values
	standardizePageBasedCounters(style, "")
	updatePageCounters(pageState, style)
	pageCounterValues := pageState.CounterValues
	// pageCounterValues will be cached in the pageMaker

	targetCollector := context.TargetCollector
	pageMaker := context.pageMaker

	// remakeState tells the makeAllPages-loop in layoutDocument()
	// whether and what to re-make.
	remakeState := &pageMaker[pageNumber-1].RemakeState

	// Evaluate and cache page values only once (for the first LineBox)
	// otherwise we suffer endless loops when the target/pseudo-element
	// spans across multiple pages
	cachedAnchors := utils.NewSet()
	cachedLookups := map[*tree.CounterLookupItem]bool{}

	for _, v := range pageMaker[:pageNumber-1] {
		cachedAnchors.Extend(v.RemakeState.Anchors)
		for _, u := range v.RemakeState.ContentLookups {
			cachedLookups[u] = true
		}
	}

	for _, child := range bo.DescendantsPlaceholders(page, true) {
		// Cache target's page counters
		anchor := string(child.Box().Style.GetAnchor())
		if anchor != "" && !cachedAnchors.Has(anchor) {
			remakeState.Anchors = append(remakeState.Anchors, anchor)
			cachedAnchors.Add(anchor)
			if context.verifying { // gopdfgo: zob. checkAnchor (ADR 0036)
				context.checkAnchor(anchor, pageNumber-1, pageCounterValues)
			}
			// Re-make of affected targeting boxes is inclusive
			targetCollector.CacheTargetPageCounters(anchor, pageCounterValues, pageNumber-1, pageMaker)
		}

		// string-set and bookmark-labels don't create boxes, only `content`
		// requires another call to makePage. There is maximum one "content"
		// item per box.
		var counterLookup *tree.CounterLookupItem
		if missingLink := child.MissingLink(); missingLink != nil {
			// A CounterLookupItem exists for the css-token "content"
			key := tree.NewFunctionKey(missingLink, "content")
			counterLookup = targetCollector.CounterLookupItems[key]
		}

		// Resolve missing (page based) counters
		if counterLookup != nil {
			callParseAgain := false

			// Prevent endless loops
			refreshMissingCounters := !cachedLookups[counterLookup]
			if refreshMissingCounters {
				remakeState.ContentLookups = append(remakeState.ContentLookups, counterLookup)
				cachedLookups[counterLookup] = true
				counterLookup.PageMakerIndex = tree.NewOptionnalInt(pageNumber - 1)
			}

			// Step 1: page based back-references
			// Marked as pending by targetCollector.cacheTargetPageCounters
			if counterLookup.Pending {
				if !pageCounterValues.Equal(counterLookup.CachedPageCounterValues) {
					counterLookup.CachedPageCounterValues = pageCounterValues.Copy()
				}
				counterLookup.Pending = false
				callParseAgain = true
			}

			// Step 2: local counters
			// If the box mixed-in page counters changed, update the content
			// and cache the new values.
			missingCounters := counterLookup.MissingCounters
			if len(missingCounters) != 0 {
				if missingCounters.Has("pages") {
					remakeState.PagesWanted = true
				}
				if refreshMissingCounters && !pageCounterValues.Equal(counterLookup.CachedPageCounterValues) {
					counterLookup.CachedPageCounterValues = pageCounterValues.Copy()
					for counterName := range missingCounters {
						counterValue := pageCounterValues[counterName]
						if counterValue != nil {
							callParseAgain = true
							// no need to loop them all
							break
						}
					}
				}
			}

			// Step 3: targeted counters
			// gopdfgo: źródło oznaczało tu stronę kotwicy (nie stronę odwołania) jako PagesWanted, żeby jej
			// ponowny układ po zmianie liczby stron wpisał nową liczbę do liczników kotwicy i przez
			// CacheTargetPageCounters oznaczył stronę odwołania. Liczbę stron wpisuje do liczników kotwic po
			// każdym obiegu UpdateTargetPages, które samo oznacza strony odwołań (ContentChanged), więc ponowny
			// układ strony kotwicy niczego nie zmieniał, a przy odkładaniu stron (ADR 0036) oznaczał stronę już
			// narysowaną: odwołanie wstecz z target-counter(…, pages) wymuszało dwa przebiegi.

			if callParseAgain {
				if context.verifying { // gopdfgo: treść strony przeliczona po jej ułożeniu (ADR 0036)
					context.noteDrift("page-based counters changed")
				}
				remakeState.ContentChanged = true
				counterLookup.ParseAgain(pageCounterValues)
			}
		}
	}

	if pageType.Blank {
		resumeAt = previousResumeAt
		tmp.nextPage = pageMaker[pageNumber-1].NextPage
	}

	// gopdfgo: treść w przepływie się skończyła, ale zostały podzielone pudełka poza przepływem (np. blok
	// pozycjonowany bezwzględnie wyższy niż strona). Zwracamy wznowienie „po ostatnim dziecku”, żeby
	// powstała następna strona z ich dalszym ciągiem; w źródle dokument kończył się tutaj i reszta ginęła.
	if resumeAt == nil && len(context.brokenOutOfFlow) != 0 {
		resumeAt = tree.RemainderResume(0)
		if (tmp.nextPage == tree.PageBreak{}) {
			tmp.nextPage = tree.PageBreak{Break: "any"}
		}
	}

	if traceMode {
		traceLogger.DumpTree(page, "end makePage")
		traceLogger.Dump(fmt.Sprintf("end makePage: resume at %s, nextPage %v", resumeAt, tmp.nextPage))
	}

	return page, resumeAt, tmp.nextPage
}

func includesResumeAt(resumeAt, pageGroupResumeAt tree.ResumeStack) bool {
	if len(pageGroupResumeAt) == 0 {
		return true
	}
	pageChildIndex, pageChildResumeAt := pageGroupResumeAt.Unpack()
	if _, in := resumeAt[pageChildIndex]; resumeAt == nil || !in {
		return false
	}
	if pageChildResumeAt == nil {
		return true
	}
	return includesResumeAt(resumeAt[pageChildIndex], pageChildResumeAt)
}

type pageGroup struct {
	name     pr.Page
	index    int
	resumeAt tree.ResumeStack
}

func updatePageGroups(pageGroups *[]pageGroup, resumeAt tree.ResumeStack, nextPage tree.PageBreak, rootBox Box, blank bool) pr.Page {
	// https://www.w3.org/TR/css-gcpm-3/#document-sequence-selectors
	// Remove or increment page groups.
	// gopdfgo: źródło usuwało elementy według indeksów sprzed usunięcia, więc przy dwóch zakończonych
	// grupach kończyło się paniką, a przy jednej liczyło strony niewłaściwej grupie
	*pageGroups = slices.DeleteFunc(*pageGroups, func(group pageGroup) bool {
		return !includesResumeAt(resumeAt, group.resumeAt)
	})
	for i := range *pageGroups {
		(*pageGroups)[i].index++
	}

	// Add page groups.
	if !blank {
		if (len(resumeAt) != 0 && nextPage.Break == "any") || nextPage.Page == "" {
			// We don’t have a forced page break |or a named page.
			return nextPage.Page
		}
		if L := len(*pageGroups); L != 0 && (*pageGroups)[L-1].name == nextPage.Page {
			// We’re already in an element whose page name is the next page name.
			return nextPage.Page
		}
	}

	// Find the box that has the named page. It is a first in-flow child of the
	// element corresponding to resumeAt.

	// Find element corrensponding to resumeAt.
	pageGroupResumeAt := resumeAt.Copy()
	if len(pageGroupResumeAt) == 0 {
		pageGroupResumeAt = tree.ResumeStack{0: nil}
	}
	var (
		currentResumeAt = pageGroupResumeAt
		currentElement  = rootBox
		parentElement   Box
		childIndex      int
	)
	for {
		var childResumeAt tree.ResumeStack
		if _, isRemainder := currentResumeAt.Remainder(); isRemainder || len(currentResumeAt) != 1 {
			break // stan wewnętrzny układu (reszta bloku, linia flex), nie indeks dziecka
		}
		childIndex, childResumeAt = currentResumeAt.Unpack()
		if childIndex < 0 || childIndex >= len(currentElement.Box().Children) || bo.GridContainerT.IsInstance(currentElement) {
			break // grid zapisuje w stosie numer wiersza, nie indeks dziecka
		}
		parentElement = currentElement
		currentElement = currentElement.Box().Children[childIndex]
		if childResumeAt == nil {
			break
		}
		currentResumeAt = childResumeAt
	}

	if blank {
		// Page is blank, don’t create a new page group and return parent’s page name.
		if parentElement == nil { // gopdfgo: wznowienie bez indeksu dziecka (np. siatka jako korzeń)
			return currentElement.Box().Style.GetPage()
		}
		return parentElement.Box().Style.GetPage()
	}

	// Find the descendant with named page.
	for {
		if currentElement.Box().Style.GetPage() == nextPage.Page {
			*pageGroups = append(*pageGroups, pageGroup{nextPage.Page, 0, pageGroupResumeAt})
			return nextPage.Page
		}
		if !bo.ParentT.IsInstance(currentElement) {
			// Shouldn’t happen.
			return nextPage.Page
		}
		var hasBroken bool
		for i, child := range currentElement.Box().Children {
			if !child.Box().IsInNormalFlow() {
				continue
			}
			currentResumeAt[childIndex] = tree.ResumeStack{i: nil}
			currentResumeAt = currentResumeAt[childIndex]
			childIndex = i
			currentElement = child
			hasBroken = true
			break
		}
		if !hasBroken {
			// Shouldn’t happen.
			return nextPage.Page
		}
	}
}

// Return one laid out page without margin boxes.
// Start with the initial values from “context.pageMaker[index]“.
// The resulting values / initial values for the next page are stored in
// the “pageMaker“.
// As the function"s name suggests: the plan is not to make all pages
// repeatedly when a missing counter was resolved, but rather re-make the
// single page where the “contentChanged“ happened.
func (context *layoutContext) remakePage(index int, pageGroups *[]pageGroup, rootBox bo.BlockLevelBoxITF, html *tree.HTML) (*bo.PageBox, tree.ResumeStack) {
	tmp := context.pageMaker[index]

	// PageType for current page, values for pageMaker[index + 1].
	// Don't modify actual pageMaker[index] values!
	pageState := tmp.PageState.Copy()
	var nextPageSide string
	switch tmp.NextPage.Break {
	case "left", "right":
		nextPageSide = tmp.NextPage.Break
	case "recto", "verso":
		directionLtr := rootBox.Box().Style.GetDirection() == pr.Ltr
		breakVerso := tmp.NextPage.Break == "verso"
		nextPageSide = "left"
		if directionLtr != breakVerso {
			nextPageSide = "right"
		}
	}
	blank := (nextPageSide == "left" && tmp.RightPage) || (nextPageSide == "right" && !tmp.RightPage) ||
		(len(context.reportedFootnotes) != 0 && tmp.ResumeAt == nil)

	side := "left"
	if tmp.RightPage {
		side = "right"
	}
	name := updatePageGroups(pageGroups, tmp.ResumeAt, tmp.NextPage, rootBox, blank)
	groups := make([]utils.PageGroup, len(*pageGroups))
	for i, g := range *pageGroups {
		groups[i] = utils.PageGroup{Name: string(g.name), Index: g.index}
	}
	pageType := utils.NewPageElement(side, string(name), index, blank, groups)
	context.styleFor.SetPageComputedStylesT(pageType, html)
	context.forcedBreak = tmp.NextPage.Break != "any" || tmp.NextPage.Page != ""
	context.marginClearance = false

	// makePage wants a pageNumber of index + 1
	pageNumber := index + 1
	page, resumeAt, nextPage := context.makePage(rootBox, pageType, tmp.ResumeAt,
		pageNumber, &pageState)

	if (nextPage == tree.PageBreak{}) {
		panic("expected nextPage")
	}

	tmp.RightPage = !tmp.RightPage

	// Check whether we need to append or update the next pageMaker item
	var pageMakerNextChanged bool
	if index+1 >= len(context.pageMaker) {
		// New page
		pageMakerNextChanged = true
	} else {
		// Check whether something changed
		next := context.pageMaker[index+1]
		// (nextResumeAt, nextNextPage, nextRightPage,nextPageState, )
		pageMakerNextChanged = !next.ResumeAt.Equals(resumeAt) ||
			next.NextPage != nextPage ||
			next.RightPage != tmp.RightPage ||
			!next.PageState.Equal(pageState)
	}
	// gopdfgo: dalsze ciągi pudełek poza przepływem (brokenOutOfFlow) też są wejściem następnej strony, choć
	// nie należą do pageMaker: strona, która teraz przenosi element pływający na następną (albo już go nie
	// przenosi), zmienia następną stronę także przy tym samym miejscu wznowienia. W źródle następna strona
	// zostawała wtedy z obiegu wcześniejszego, bez tego elementu albo z nim podwójnie.
	if index < len(context.brokenAfterPage) && !sameBrokenOutOfFlow(context.brokenAfterPage[index], context.brokenOutOfFlow) {
		pageMakerNextChanged = true
	}
	for len(context.brokenAfterPage) <= index {
		context.brokenAfterPage = append(context.brokenAfterPage, nil)
	}
	context.brokenAfterPage[index] = maps.Clone(context.brokenOutOfFlow)
	// gopdfgo: tak samo przypisy przeniesione na następną stronę (reportedFootnotes, CSS GCPM § 2): strona,
	// która teraz przenosi inne przypisy niż w obiegu wcześniejszym, zmienia następną stronę także przy tym
	// samym miejscu wznowienia. To te same pudełka w każdym obiegu (przypisy z originalFootnotes), więc
	// porównujemy je wprost.
	if index < len(context.reportedAfterPage) && !slices.Equal(context.reportedAfterPage[index], context.reportedFootnotes) {
		pageMakerNextChanged = true
	}
	for len(context.reportedAfterPage) <= index {
		context.reportedAfterPage = append(context.reportedAfterPage, nil)
	}
	context.reportedAfterPage[index] = slices.Clone(context.reportedFootnotes)

	// gopdfgo: w przebiegu sprawdzającym (ADR 0036) stan następnej strony ma być taki jak w pierwszym
	if pageMakerNextChanged && context.verifying {
		context.noteDrift(fmt.Sprintf("state after page %d changed", pageNumber))
	}
	if pageMakerNextChanged {
		// Reset remakeState
		remakeState := tree.RemakeState{}
		// Setting contentChanged to true ensures remake.
		// If resumeAt  == nil  (last page) it must be false to prevent endless
		// loops and list index out of range (see #794).
		remakeState.ContentChanged = resumeAt != nil
		item := tree.PageMaker{
			ResumeAt: resumeAt, NextPage: nextPage, RightPage: tmp.RightPage,
			PageState: pageState, RemakeState: remakeState,
		}
		if index+1 >= len(context.pageMaker) {
			context.pageMaker = append(context.pageMaker, item)
		} else {
			context.pageMaker[index+1] = item
		}
	}

	return page, resumeAt
}

// maxOutOfFlowPages (gopdfgo) ogranicza liczbę kolejnych stron z samą treścią poza przepływem.
const maxOutOfFlowPages = 1000

// Return a list of laid out pages without margin boxes.
// Re-make pages only if necessary.
func (context *layoutContext) makeAllPages(rootBox bo.BlockLevelBoxITF, html *tree.HTML, pages []*bo.PageBox) []*bo.PageBox {
	var (
		out               []*bo.PageBox
		i                 = 0
		reportedFootnotes []Box
		pageGroups        []pageGroup
	)

	stalledPages := 0   // kolejne strony bez postępu
	outOfFlowPages := 0 // kolejne strony z samą treścią poza przepływem
	for {
		remakeState := context.pageMaker[i].RemakeState
		var (
			resumeAt tree.ResumeStack
			page     *bo.PageBox
			remade   bool
		)
		if len(pages) == 0 || remakeState.ContentChanged || remakeState.PagesWanted {
			logger.ProgressLogger.Printf("Step 5 - Creating layout - Page %d", i+1)
			// Reset remakeState
			context.pageMaker[i].RemakeState = tree.RemakeState{}
			page, resumeAt = context.remakePage(i, &pageGroups, rootBox, html)
			remade = true
			reportedFootnotes = context.reportedFootnotes
			out = append(out, page)
		} else {
			logger.ProgressLogger.Printf("Step 5 - Creating layout - Page %d (up-to-date)", i+1)
			resumeAt = context.pageMaker[i+1].ResumeAt
			out = append(out, pages[i])
			// gopdfgo: strona ułożona od nowa po stronie wziętej z obiegu wcześniejszego dostawała dalsze
			// ciągi pudełek poza przepływem od ostatniej strony ułożonej w tym obiegu, często odległej:
			// element pływający przeniesiony ze strony 125 stawał drugi raz na górze strony 129 (książka ze
			// spisem treści w testdata/books). Odtwarzamy to, co ta strona zostawiła, gdy ją ułożono; strona
			// ułożona od nowa jest wtedy funkcją tego samego stanu co w układzie po kolei (zob. też remakePage
			// i ADR 0036).
			context.brokenOutOfFlow = make(map[Box]brokenBox)
			if i < len(context.brokenAfterPage) {
				maps.Copy(context.brokenOutOfFlow, context.brokenAfterPage[i])
			}
			// gopdfgo: tak samo przypisy przeniesione na następną stronę. W źródle następna strona ułożona od
			// nowa brała przypisy przeniesione przez ostatnią stronę ułożoną w tym obiegu (przypis drugi raz,
			// dalej w dokumencie) albo żadnych (przypis ginął), a strona wzięta z obiegu wcześniejszego jako
			// ostatnia kończyła dokument bez strony z przeniesionymi przypisami.
			context.reportedFootnotes = nil
			if i < len(context.reportedAfterPage) {
				context.reportedFootnotes = slices.Clone(context.reportedAfterPage[i])
			}
			reportedFootnotes = context.reportedFootnotes
		}

		i += 1
		// gopdfgo: bezpiecznik. Strona, która kończy się dokładnie tam, gdzie się zaczęła, nie zrobiła
		// postępu; jedna taka strona bywa uprawniona (pusta strona przed break-before: right, strona
		// z samym dalszym ciągiem pudełek poza przepływem), ale trzy z rzędu oznaczają pętlę. Kończymy
		// wtedy dokument z ostrzeżeniem, zamiast tworzyć strony w nieskończoność.
		// gopdfgo: strona, która umieściła dalszy ciąg pudełka poza przepływem albo czeka na pudełko
		// odłożone, robi postęp (pudełko pozycjonowane wyższe niż trzy strony ginęło); takich stron z rzędu
		// dopuszczamy jednak najwyżej maxOutOfFlowPages.
		if resumeAt != nil && resumeAt.Equals(context.pageMaker[i-1].ResumeAt) {
			if remade && context.outOfFlowProgress {
				outOfFlowPages++
			} else {
				stalledPages++
			}
			if stalledPages >= 3 || outOfFlowPages >= maxOutOfFlowPages {
				logger.WarningLogger.Printf("layout makes no progress since page %d; the remaining content was skipped", i-2)
				resumeAt, reportedFootnotes = nil, nil
			}
		} else {
			stalledPages, outOfFlowPages = 0, 0
		}
		// gopdfgo: strona gotowa do rysowania w trakcie układu (ADR 0027)
		context.pageRemade = remade
		if context.pageDone != nil && !context.pageDone(i-1, out) {
			return out
		}
		if resumeAt == nil && len(reportedFootnotes) == 0 {
			// Throw away obsolete pages and content
			context.pageMaker = context.pageMaker[:i+1]
			for k := range context.brokenOutOfFlow {
				delete(context.brokenOutOfFlow, k)
			}
			context.reportedFootnotes = context.reportedFootnotes[:0]
			return out
		}
	}
}

// emptyFragment (gopdfgo) zwraca kopię pudełka i jego wznowienia dla strony, na której nie stanie nic z jego
// treści w przepływie: pudełka otwarte w miejscu wznowienia ciągną się przez stronę, a ich dzieci od tego miejsca
// zostają na później. Schodzimy tylko przez zwykłe bloki, bo w pozostałych pudełkach (flex, siatka, tabela,
// kolumny) wznowienie nie jest indeksem dziecka. Źródło usuwało dzieci tylko najgłębszego pudełka, więc rodzeństwo
// jego przodków było drukowane za wcześnie i drugi raz, a wznowienie za usuniętymi dziećmi kończyło się paniką.
func emptyFragment(box_ Box, resumeAt tree.ResumeStack) (Box, tree.ResumeStack) {
	style := box_.Box().Style
	plain := bo.BlockT.IsInstance(box_) && !box_.Box().IsTableWrapper && !bo.FlexContainerT.IsInstance(box_) &&
		!bo.GridContainerT.IsInstance(box_) && style.GetColumnWidth().Tag == pr.Auto && style.GetColumnCount().String == "auto"
	skip := -1
	var inner tree.ResumeStack
	if len(resumeAt) == 1 {
		skip, inner = resumeAt.Unpack()
	}
	children := box_.Box().Children
	if !plain || skip < 0 || skip >= len(children) {
		box_ = bo.CopyWithChildren(box_, nil)
		box_.Box().ForceFragmentation = true
		return box_, nil
	}
	kept, innerResumeAt := children[:skip:skip], tree.ResumeStack(nil)
	if child := children[skip]; inner != nil && bo.BlockT.IsInstance(child) {
		if deeper, deeperResumeAt := emptyFragment(child, inner); deeperResumeAt != nil {
			kept, innerResumeAt = append(kept, deeper), deeperResumeAt
		}
	}
	box_ = bo.CopyWithChildren(box_, kept)
	box_.Box().ForceFragmentation = true
	return box_, tree.ResumeStack{skip: innerResumeAt}
}

// rootMarginFillsPage (gopdfgo) mówi, czy górny margines elementu głównego sięga dolnej krawędzi obszaru
// strony lub dalej, tak że na tej stronie nie zmieści się nic z jego treści (zob. makePage).
func rootMarginFillsPage(context *layoutContext, root Box, page *bo.PageBox) bool {
	box := root.Box()
	if context.behavior.Continuous || context.pageBottom == pr.Inf || len(box.Children) == 0 || box.IsFloated() {
		return false
	}
	margin := box.Style.GetMarginTop()
	if margin.Tag == pr.Auto {
		return false
	}
	top := pr.ResolvePercentage(margin, page.Width.V()).V()
	return top > 0 && box.PositionY+top >= context.pageBottom
}

// sameBrokenOutOfFlow (gopdfgo) mówi, czy dwa stany dalszych ciągów pudełek poza przepływem dają następnej
// stronie to samo (zob. remakePage). Pudełka z różnych obiegów to różne kopie, więc porównujemy element,
// pseudoelement, miejsce wznowienia i rodzaj dalszego ciągu, w kolejności zgłoszenia.
func sameBrokenOutOfFlow(a, b map[Box]brokenBox) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := orderedBroken(a), orderedBroken(b)
	for i := range x {
		u, v := x[i], y[i]
		ub, vb := u.box.Box(), v.box.Box()
		if ub.Element != vb.Element || ub.PseudoType != vb.PseudoType || !u.resumeAt.Equals(v.resumeAt) ||
			u.pushed != v.pushed || u.deferredPages != v.deferredPages || u.icb != v.icb || u.nextColumn != v.nextColumn ||
			u.pushedFrom != v.pushedFrom || u.owner != v.owner {
			return false
		}
	}
	return true
}
