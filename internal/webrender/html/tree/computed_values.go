package tree

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/css/validation"
	"github.com/polestorm/gopdfgo/internal/webrender/logger"
	"github.com/polestorm/gopdfgo/internal/webrender/text"

	"github.com/polestorm/gopdfgo/internal/webrender/css/parser"
	pr "github.com/polestorm/gopdfgo/internal/webrender/css/properties"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
	"golang.org/x/net/html"
)

// Convert *specified* property values (the result of the cascade and
// inheritance) into *computed* values (that are inherited).

// :copyright: Copyright 2011-2014 Simon Sapin and contributors, see AUTHORS.
// :license: BSD, see LICENSE for details.

var (
	// These are unspecified, other than 'thin' <='medium' <= 'thick'.
	// Values are in pixels.
	borderWidthKeywords = map[pr.Keyword]pr.Float{
		pr.Thin:   1,
		pr.Medium: 3,
		pr.Thick:  5,
	}

	// gopdfgo: tablica bolder/lighter dla wielokrotności 100 zastąpiona przez relativeFontWeight

	// Maps property names to functions returning the computed values
	computerFunctions = [pr.NbProperties]computerFunc{}

	// to avoid declaration cycle
	tmp = [pr.NbProperties]computerFunc{
		pr.PBackgroundImage:    backgroundImage,
		pr.PListStyleImage:     listStyleImage,
		pr.PBackgroundPosition: backgroundPosition,
		pr.PObjectPosition:     objectPosition,
		pr.PTransformOrigin:    transformOrigin,
		pr.PColor:              colorProperty,   // gopdfgo: CSS Color 5 § 4.2
		pr.PPerspectiveOrigin:  transformOrigin, // gopdfgo: CSS Transforms 2 § 8
		pr.PPerspective:        perspective,     // gopdfgo: CSS Transforms 2 § 7

		pr.PBorderSpacing:           borderSpacing,
		pr.PSize:                    size,
		pr.PClip:                    clip,
		pr.PBorderTopLeftRadius:     borderRadius,
		pr.PBorderTopRightRadius:    borderRadius,
		pr.PBorderBottomLeftRadius:  borderRadius,
		pr.PBorderBottomRightRadius: borderRadius,

		pr.PBreakBefore: break_,
		pr.PBreakAfter:  break_,

		pr.PTop:                     length,
		pr.PRight:                   length,
		pr.PLeft:                    length,
		pr.PBottom:                  length,
		pr.PMarginTop:               length,
		pr.PMarginRight:             length,
		pr.PMarginBottom:            length,
		pr.PMarginLeft:              length,
		pr.PHeight:                  length,
		pr.PWidth:                   length,
		pr.PMinWidth:                length,
		pr.PMinHeight:               length,
		pr.PMaxWidth:                length,
		pr.PMaxHeight:               length,
		pr.PPaddingTop:              length,
		pr.PPaddingRight:            length,
		pr.PPaddingBottom:           length,
		pr.PPaddingLeft:             length,
		pr.PTextIndent:              textIndent,
		pr.POutlineOffset:           length,
		pr.PHyphenateLimitZone:      length,
		pr.PFlexBasis:               length,
		pr.PTextUnderlineOffset:     length,
		pr.PTextDecorationThickness: length,

		pr.PBleedLeft:         bleed,
		pr.PBleedRight:        bleed,
		pr.PBleedTop:          bleed,
		pr.PBleedBottom:       bleed,
		pr.PLetterSpacing:     pixelLength,
		pr.PBackgroundSize:    backgroundSize,
		pr.PImageOrientation:  imageOrientation,
		pr.PBorderTopWidth:    borderWidth,
		pr.PBorderRightWidth:  borderWidth,
		pr.PBorderLeftWidth:   borderWidth,
		pr.PBorderBottomWidth: borderWidth,
		pr.PColumnRuleWidth:   borderWidth,
		pr.POutlineWidth:      borderWidth,
		pr.PColumnWidth:       columnWidth,

		pr.PBorderImageSlice:  borderImageSlice,
		pr.PBorderImageWidth:  borderImageWidth,
		pr.PBorderImageOutset: borderImageOutset,
		pr.PBorderImageRepeat: borderImageRepeat,
		pr.PMaskBorderSlice:   borderImageSlice,
		pr.PMaskBorderWidth:   borderImageWidth,
		pr.PMaskBorderOutset:  borderImageOutset,
		pr.PMaskBorderRepeat:  borderImageRepeat,

		pr.PGridTemplateColumns: gridTemplate,
		pr.PGridTemplateRows:    gridTemplate,
		pr.PGridAutoColumns:     gridAuto,
		pr.PGridAutoRows:        gridAuto,

		pr.PColumnGap:     gap,
		pr.PRowGap:        gap,
		pr.PContent:       content,
		pr.PDisplay:       display,
		pr.PContinue:      continueValue,
		pr.PFloat:         floating,
		pr.PFontSize:      fontSize,
		pr.PFontWeight:    fontWeight,
		pr.PLineHeight:    lineHeight,
		pr.PAnchor:        anchor,
		pr.PLang:          lang,
		pr.PQuotes:        quotes,
		pr.PTabSize:       tabSize,
		pr.PTransform:     transforms,
		pr.PTranslate:     transforms, // gopdfgo: CSS Transforms 2 § 5.1
		pr.PBoxShadow:     boxShadows,
		pr.PTextShadow:    boxShadows,
		pr.PClipPath:      clipPath,
		pr.PFilter:        filters,
		pr.PVerticalAlign: verticalAlign,
		pr.PWordSpacing:   wordSpacing,
		pr.PTextAlignAll:  textAlignAll,
		pr.PTextAlignLast: textAlignAll,
		pr.PBookmarkLabel: bookmarkLabel,
		pr.PStringSet:     stringSet,
		pr.PLink:          link,
	}
)

func init() {
	if pr.InitialValues.GetBorderTopWidth().Value != borderWidthKeywords[pr.Medium] {
		panic("border-top-width and medium should be the same !")
	}

	// In "portrait" orientation.
	for _, size := range pr.PageSizes {
		if size[0].Value > size[1].Value {
			panic("page size should be in portrait orientation")
		}
	}

	computerFunctions = tmp
}

type computerFunc = func(*ComputedStyle, pr.KnownProp, pr.CssProperty) pr.CssProperty

// backgroundImage computes lenghts in gradient background-image.
func backgroundImage(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Images)
	for i, image := range value {
		switch gradient := image.(type) {
		case pr.LinearGradient:
			for j, cl := range gradient.ColorStops {
				if !cl.Position.IsNone() {
					cl.Position = length_(computer, pr.TaggedDim{Dimension: cl.Position}, -1, false).Dimension
					gradient.ColorStops[j] = cl
				}
			}
			image = gradient
		case pr.ConicGradient:
			// gopdfgo: pozycje przystanków są już procentami obrotu; zostaje środek
			gradient.Center = centers(computer, []pr.CenterPos{gradient.Center})[0]
			image = gradient
		case pr.RadialGradient:
			for j, cl := range gradient.ColorStops {
				if !cl.Position.IsNone() {
					cl.Position = length_(computer, pr.TaggedDim{Dimension: cl.Position}, -1, false).Dimension
					gradient.ColorStops[j] = cl
				}
			}
			gradient.Center = centers(computer, []pr.CenterPos{gradient.Center})[0]
			if gradient.Size.IsExplicit() {
				l := _lengthOrPercentageTuple2(computer, gradient.Size.Explicit.ToSlice())
				gradient.Size.Explicit = pr.Point{l[0], l[1]}
			}
			image = gradient
		}
		value[i] = image
	}
	return value
}

// listStyleImage (gopdfgo) wylicza długości w gradiencie list-style-image tak jak w background-image.
func listStyleImage(computer *ComputedStyle, _ pr.KnownProp, value pr.CssProperty) pr.CssProperty {
	image, ok := value.(pr.Image)
	if !ok {
		return value
	}
	return backgroundImage(computer, pr.PBackgroundImage, pr.Images{image}).(pr.Images)[0]
}

func centers(computer *ComputedStyle, value pr.Centers) pr.Centers {
	out := make(pr.Centers, len(value))
	for index, v := range value {
		out[index] = pr.CenterPos{
			OriginX: v.OriginX,
			OriginY: v.OriginY,
			Pos: pr.Point{
				length_(computer, pr.TaggedDim{Dimension: v.Pos[0]}, -1, false).Dimension,
				length_(computer, pr.TaggedDim{Dimension: v.Pos[1]}, -1, false).Dimension,
			},
		}
	}
	return out
}

// backgroundPosition compute lengths in background-position.
func backgroundPosition(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Centers)
	return centers(computer, value)
}

func objectPosition(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.CenterPos)
	return centers(computer, pr.Centers{value})[0]
}

func transformOrigin(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	// gopdfgo: transform-origin niesie też składową z (pr.TransformOrigin)
	if value, ok := _value.(pr.TransformOrigin); ok {
		l := _lengthOrPercentageTuple2(computer, []pr.Dimension{value.Point[0], value.Point[1], value.Z})
		return pr.TransformOrigin{Point: pr.Point{l[0], l[1]}, Z: l[2]}
	}
	value := _value.(pr.Point)
	l := _lengthOrPercentageTuple2(computer, value.ToSlice())
	return pr.Point{l[0], l[1]}
}

func clip(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	return lengths_(computer, _value.(pr.Values))
}

// Compute the lists of lengths that can be percentages.
// returns a slice with same length as input
func lengths_(computer *ComputedStyle, value pr.Values) pr.Values {
	out := make(pr.Values, len(value))
	for index, v := range value {
		out[index] = length_(computer, v, -1, true)
	}
	return out
}

// Compute the lists of lengths that can be percentages.
func size(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	if orientation, ok := _value.(pr.PageOrientation); ok {
		// gopdfgo: słowo, którego kaskada stron nie zamieniła na rozmiar (poza @page): arkusz A4
		_value = orientation.Orient(pr.A4)
	}
	value := _value.(pr.Point)
	for index, v := range value {
		value[index] = length_(computer, v.Tagged(), -1, true).Dimension
	}
	return value
}

func borderSpacing(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Point)
	values := pr.Values{value[0].Tagged(), value[1].Tagged()}
	tmp := lengths_(computer, values)
	if computer.snapsLengths() {
		// gopdfgo: Chromium obcina border-spacing do całych pikseli (ADR 0013)
		for i := range tmp {
			if tmp[i].Calc == nil && tmp[i].Value > 0 {
				tmp[i].Value = pr.Float(math.Floor(float64(tmp[i].Value) + 1e-4))
			}
		}
	}
	return pr.Point{tmp[0].Dimension, tmp[1].Dimension}
}

func borderRadius(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Point)
	var out pr.Point
	for index, v := range value {
		out[index] = length_(computer, v.Tagged(), -1, false).Dimension
	}
	return out
}

// Compute the lists of lengths that can be percentages.
func _lengthOrPercentageTuple2(computer *ComputedStyle, value []pr.Dimension) []pr.Dimension {
	out := make([]pr.Dimension, len(value))
	for index, v := range value {
		out[index] = length_(computer, v.Tagged(), -1, false).Dimension
	}
	return out
}

// Compute the “break-before“ and “break-after“ pr.
func break_(_ *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.String)
	if value == "always" {
		return pr.String("page")
	}
	return value
}

func length(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	return length_(computer, value, -1, false)
}

// gopdfgo: text-indent niesie obok długości słowa hanging i each-line (CSS Text 3 § 7.1)
func textIndent(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TextIndent)
	value.TaggedDim = length_(computer, value.TaggedDim, -1, false)
	return value
}

func asPixels(v pr.TaggedDim, pixelsOnly bool) pr.TaggedDim {
	if pixelsOnly {
		v.Unit = pr.Scalar
	}
	return v
}

// Computes a length “value“.
// passing a negative fontSize means null
// Always returns a Value which is interpreted as float64 if Unit is zero.
// pixelsOnly=false
func length_(computer *ComputedStyle, value pr.TaggedDim, fontSize pr.Float, pixelsOnly bool) pr.TaggedDim {
	if value.Tag == pr.Auto || value.Tag == pr.Content || value.Tag == pr.FromFont {
		return value
	}
	if value.Calc != nil {
		// gopdfgo: calc() sprowadzamy do pikseli albo do procentu z dodatkiem w pikselach
		toPixels := func(v pr.Float, unit pr.Unit) pr.Float {
			return length_(computer, pr.Dimension{Value: v, Unit: unit}.Tagged(), fontSize, false).Value
		}
		result, err := value.Calc.Resolve(toPixels)
		if err != nil && !pixelsOnly && value.Calc.HasPercentage() {
			// gopdfgo: min(), max() i clamp() z procentem nie sprowadzają się do sumy pikseli i procentu;
			// wyrażenie zostaje (z długościami w pikselach) i jest liczone w układzie jak procent
			return pr.Dimension{Unit: pr.Perc, Calc: value.Calc.Freeze(toPixels)}.Tagged()
		}
		// gopdfgo: NaN (np. round(10px, 0px)) działa jak 0 (CSS Values 4 § 10.9)
		result.Pixels = result.Pixels.NaNToZero()
		if err != nil || result.Percent == 0 || pixelsOnly {
			return asPixels(pr.Dimension{Value: result.Pixels, Unit: pr.Px}.Tagged(), pixelsOnly)
		}
		return pr.Dimension{Value: result.Percent, Unit: pr.Perc, Offset: result.Pixels}.Tagged()
	}
	if value.Value == 0 {
		return asPixels(pr.ZeroPixels.Tagged(), pixelsOnly)
	}

	var result pr.Float
	switch unit := value.Unit; unit {
	case pr.Px:
		return asPixels(value, pixelsOnly)
	case pr.Pt, pr.Pc, pr.In, pr.Cm, pr.Mm, pr.Q:
		// Convert absolute lengths to pixels
		result = value.Value * pr.LengthsToPixels[unit]
	case pr.Vw, pr.Vh, pr.Vmin, pr.Vmax:
		// gopdfgo: procent obszaru pierwszej strony; w kontekście @page i pól marginesowych procent
		// arkusza domyślnego (zob. defaultPageBoxWidth)
		var width, height pr.Float
		if _, isPage := computer.element.(utils.PageElement); isPage {
			width, height = pr.Float(defaultPageBoxWidth), pr.Float(defaultPageBoxHeight)
		} else {
			width, height = computer.viewport.size()
		}
		switch unit {
		case pr.Vw:
			result = value.Value * width / 100
		case pr.Vh:
			result = value.Value * height / 100
		case pr.Vmin:
			result = value.Value * min(width, height) / 100
		default:
			result = value.Value * max(width, height) / 100
		}
	case pr.Em, pr.Ex, pr.Ch, pr.Rem, pr.Lh, pr.Rlh, pr.Cap, pr.Ic, pr.Rex, pr.Rch, pr.Rcap, pr.Ric:
		if fontSize < 0 {
			fontSize = computer.GetFontSize().Value
		}
		var fonts text.FontConfiguration
		if computer.textContext != nil {
			fonts = computer.textContext.Fonts()
		}
		switch unit {
		case pr.Ex:
			ratio := text.CharacterRatio(computer, computer.cache, false, fonts)
			result = value.Value * fontSize * ratio
		case pr.Ch:
			ratio := text.CharacterRatio(computer, computer.cache, true, fonts)
			result = value.Value * fontSize * ratio
		case pr.Em:
			result = value.Value * fontSize
		case pr.Rem:
			result = value.Value * computer.rootReference().GetFontSize().Value
		case pr.Lh:
			line, _ := text.StrutLayout(computer, computer.textContext)
			result = value.Value * line
		case pr.Rlh:
			line, _ := text.StrutLayout(computer.rootReference(), computer.textContext)
			result = value.Value * line
		// gopdfgo: cap, ic i jednostki względem fontu elementu głównego (CSS Values 4 § 6.1.1, 6.1.2);
		// źródło ich nie znało
		case pr.Cap:
			result = value.Value * fontSize * text.FontRatio(computer, computer.cache, text.RatioCap, fonts)
		case pr.Ic:
			result = value.Value * fontSize * text.FontRatio(computer, computer.cache, text.RatioIc, fonts)
		default:
			result = value.Value * rootFontRatio(computer, unit, fonts)
		}
	default:
		// A percentage or "auto": no conversion needed.
		return value
	}

	return asPixels(pr.Dimension{Value: result, Unit: pr.Px}.Tagged(), pixelsOnly)
}

func bleed(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Tag == pr.Auto {
		if computer.GetMarks().Crop {
			return pr.Dimension{Value: 8, Unit: pr.Px}.Tagged() // 6pt
		}
		return pr.ZeroPixels.Tagged()
	}
	return length_(computer, value, -1, false)
}

func pixelLength(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Tag == pr.Normal {
		return value
	}
	out := length_(computer, value, -1, true)
	return out
}

// Compute the “background-size“ pr.
func backgroundSize(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Sizes)
	out := make(pr.Sizes, len(value))
	for index, v := range value {
		if v.Tag == pr.Contain || v.Tag == pr.Cover {
			out[index] = pr.Size{Tag: v.Tag}
		} else {
			out[index] = pr.Size{
				Width:  length_(computer, v.Width, -1, false),
				Height: length_(computer, v.Height, -1, false),
			}
		}
	}
	return out
}

// Compute the “image-orientation“ properties.
func imageOrientation(_ *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.SBoolFloat)
	if value.String == "none" || value.String == "from-image" {
		return _value
	}
	angle := value.Float
	value.Float = pr.Fl(int(math.Round(float64(angle)/math.Pi*2)) % 4 * 90)
	return value
}

// Compute the “border-*-width“ pr.
// value.String may be the string representation of an int
func borderWidth(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	// style prop is just before width
	style := computer.Get(pr.PropKey{KnownProp: name - 1}).(pr.String)

	if style == "none" || style == "hidden" {
		return pr.FToV(0)
	}
	return borderWidthValue(computer, value)
}

// borderWidthValue (gopdfgo) wylicza szerokość obramowania bez względu na styl obramowania.
func borderWidthValue(computer *ComputedStyle, value pr.TaggedDim) pr.CssProperty {
	if bw, in := borderWidthKeywords[value.Tag]; in {
		return bw.ToValue()
	}
	d := length_(computer, value, -1, true)
	if d.Calc == nil && computer.snapsLengths() {
		d.Value = snapBorderWidth(d.Value)
	}
	return d
}

// snapBorderWidth (gopdfgo) realizuje „snap a length as a border width” z CSS Values 4 § 6.1 dla piksela
// urządzenia równego pikselowi CSS, czyli tak, jak drukuje Chromium: szerokość między 0 a 1 px rośnie
// do 1 px, większa jest obcinana w dół do całych pikseli (ADR 0009).
func snapBorderWidth(width pr.Float) pr.Float {
	if width <= 0 {
		return width
	}
	if width < 1 {
		return 1
	}
	return pr.Float(math.Floor(float64(width) + 1e-4))
}

// Compute the “border-image-slice“ property.
func borderImageSlice(_ *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	var (
		values         = _value.(pr.Values)
		computedValues pr.Values
		fill           pr.TaggedDim
	)
	for _, value := range values {
		if value.Tag == pr.Fill {
			fill = value
		} else {
			if value.Unit != pr.Scalar {
				value.Unit = pr.Perc
			}
			computedValues = append(computedValues, value)
		}
	}

	switch len(computedValues) {
	case 1:
		computedValues = computedValues.Repeat(4)
	case 2:
		computedValues = computedValues.Repeat(2)
	case 3:
		computedValues = append(computedValues, computedValues[1])
	}
	return append(computedValues, fill)
}

// Compute the “border-image-width“ property.
func borderImageWidth(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	values := append(pr.Values(nil), _value.(pr.Values)...)
	// gopdfgo: długości (em, calc() itd.) sprowadzamy do pikseli, a calc() z procentem do procentu
	// z dodatkiem (CSS Backgrounds 3 § 6.3: wartością obliczoną jest długość bezwzględna albo procent);
	// źródło zostawiało wartości określone, więc np. calc(100px) rysowało się jak 0
	for i, value := range values {
		if value.Tag != pr.Auto && value.Unit != pr.Scalar && value.Unit != pr.Perc {
			values[i] = length_(computer, value, -1, false)
		} else if value.Calc != nil {
			values[i] = length_(computer, value, -1, false)
		}
	}
	switch len(values) {
	case 1:
		return values.Repeat(4)
	case 2:
		return values.Repeat(2)
	case 3:
		values = append(values, values[1])
	}
	return values
}

// Compute the “border-image-outset“ property.
func borderImageOutset(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	values := _value.(pr.Values)
	for i, value := range values {
		if value.Unit == pr.Scalar {
			values[i] = value
		} else {
			// gopdfgo: -1 (font elementu) zamiast 0, jak w computeTrackBreadth
			values[i] = length_(computer, value, -1, false)
		}
	}

	switch len(values) {
	case 1:
		return values.Repeat(4)
	case 2:
		return values.Repeat(2)
	case 3:
		values = append(values, values[1])
	}
	return values
}

// Compute the “border-image-repeat“ property.
func borderImageRepeat(_ *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	values := _value.(pr.Strings)
	if len(values) == 1 {
		return pr.Strings{values[0], values[0]}
	}
	return values
}

// Compute the “column-width“ property.
func columnWidth(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	return length_(computer, value, -1, false)
}

// Compute the “column-gap“ property.
func gap(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Tag == pr.Normal {
		return value
	}
	return length_(computer, value, -1, false)
}

func computeAttrFunction(computer *ComputedStyle, values pr.AttrData) (out pr.ContentProperty, err error) {
	attrName, typeOrUnit, fallback := values.Name, values.TypeOrUnit, values.Fallback
	node, ok := computer.ownElement().(*utils.HTMLNode)
	if !ok {
		return
	}

	var prop pr.InnerContent
	// gopdfgo: w dokumencie HTML nazwy atrybutów są pisane małymi literami, więc nazwę z attr() też do nich
	// sprowadzamy (CSS Values 5 § 7.7; WPT content-attr-case-001); źródło szukało nazwy dosłownie
	// (atrybuty elementów MathML i SVG rozróżniają wielkość liter, WPT attr-case-sensitivity-003)
	if node.Namespace == "" || node.Namespace == "html" {
		attrName = strings.ToLower(attrName)
	}
	attrValue := node.Get(attrName)
	if attrValue == "" && fallback != nil {
		atrValue_, ok := fallback.(pr.InnerContent)
		if !ok {
			return out, fmt.Errorf("fallback type not supported : %T", fallback)
		}
		prop = atrValue_
	} else {
		switch typeOrUnit {
		case "string":
			prop = pr.String(attrValue) // Keep the string
		case "url":
			if strings.HasPrefix(attrValue, "#") {
				prop = pr.TaggedString{Tag: pr.Internal, S: utils.Unquote(attrValue[1:])}
			} else {
				u, err := utils.SafeUrljoin(computer.baseUrl, attrValue, false)
				if err != nil {
					return out, err
				}
				prop = pr.TaggedString{Tag: pr.External, S: u}
			}
		case "color":
			prop = pr.Color(parser.ParseColorString(strings.TrimSpace(attrValue)))
		case "integer":
			i, err := strconv.Atoi(strings.TrimSpace(attrValue))
			if err != nil {
				return out, err
			}
			prop = pr.Int(i)
		case "number":
			f, err := strconv.ParseFloat(strings.TrimSpace(attrValue), 64)
			if err != nil {
				return out, err
			}
			prop = pr.Float(f)
		case "%":
			f, err := strconv.ParseFloat(strings.TrimSpace(attrValue), 64)
			if err != nil {
				return out, err
			}
			prop = pr.Dimension{Value: pr.Float(f), Unit: pr.Perc}.Tagged()
			typeOrUnit = "length"
		default:
			unit, isUnit := validation.LENGTHUNITS[typeOrUnit]
			angle, isAngle := validation.AngleUnits[typeOrUnit]
			if isUnit {
				f, err := strconv.ParseFloat(strings.TrimSpace(attrValue), 64)
				if err != nil {
					return out, err
				}
				prop = pr.Dimension{Value: pr.Float(f), Unit: unit}.Tagged()
				typeOrUnit = "length"
			} else if isAngle {
				f, err := strconv.ParseFloat(strings.TrimSpace(attrValue), 64)
				if err != nil {
					return out, err
				}
				prop = pr.Dimension{Value: pr.Float(f), Unit: angle}.Tagged()
				typeOrUnit = "angle"
			}
		}
	}
	return pr.ContentProperty{Type: typeOrUnit, Content: prop}, nil
}

func contentList(computer *ComputedStyle, values pr.ContentProperties) (pr.ContentProperties, error) {
	var computedValues pr.ContentProperties
	for _, value := range values {
		var computedValue pr.ContentProperty
		switch value.Type {
		case "string", "content", "url", "quote", "leader()":
			computedValue = value
		case "image": // gopdfgo: długości w gradientach jak w background-image
			image := value.Content.(pr.ContentImage).Image
			switch gradient := image.(type) { // kopia przystanków: backgroundImage zmienia je w miejscu
			case pr.LinearGradient:
				gradient.ColorStops = append([]pr.ColorStop(nil), gradient.ColorStops...)
				image = gradient
			case pr.RadialGradient:
				gradient.ColorStops = append([]pr.ColorStop(nil), gradient.ColorStops...)
				image = gradient
			}
			image = backgroundImage(computer, 0, pr.Images{image}).(pr.Images)[0]
			computedValue = pr.ContentProperty{Type: "image", Content: pr.ContentImage{Image: image}}
		case "attr()":
			attr, ok := value.Content.(pr.AttrData)
			if !ok || attr.TypeOrUnit != "string" {
				panic(fmt.Sprintf("invalid attr() property : %v", value.Content))
			}
			var err error
			computedValue, err = computeAttrFunction(computer, attr)
			if err != nil {
				return nil, err
			}
		case "counter()", "counters()", "content()", "element()", "string()":
			// Other values need layout context, their computed value cannot be
			// better than their specified value yet.
			// See build.computeContentList.
			computedValue = value
		case "target-counter()", "target-counters()", "target-text()":
			prop, ok := value.Content.(pr.SContentProps)
			if !ok || len(prop) == 0 {
				return nil, fmt.Errorf("expected a non empty list of String or ContentProperty, got %v", value.Content)
			}
			anchorToken := prop[0].ContentProperty
			if anchorToken.Type == "attr()" {
				proper, err := computeAttrFunction(computer, anchorToken.Content.(pr.AttrData))
				if err != nil {
					return nil, err
				}
				if !proper.IsNone() {
					computedValue = pr.ContentProperty{Type: value.Type, Content: append(pr.SContentProps{{ContentProperty: proper}}, prop[1:]...)}
				}
			} else {
				computedValue = value
			}
		}
		if computedValue.IsNone() {
			logger.WarningLogger.Printf("Unable to compute %v's value for content: %v\n", computer.ownElement(), value)
		} else {
			computedValues = append(computedValues, computedValue)
		}
	}
	return computedValues, nil
}

// Compute the “bookmark-label“ property.
func bookmarkLabel(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	if value, ok := _value.(pr.ContentProperties); ok {
		out, err := contentList(computer, value)
		if err != nil {
			logger.WarningLogger.Printf("error computing bookmark-label : %s\n", err)
			return pr.ContentProperties{}
		}
		return out
	}
	return pr.ContentProperties{}
}

// Compute the “string-set“ property.
func stringSet(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	// Spec asks for strings after custom keywords, but we allow content-lists
	if stringset, ok := _value.(pr.StringSet); ok {
		out := make(pr.SContents, len(stringset.Contents))
		for i, sset := range stringset.Contents {
			v, err := contentList(computer, sset.Contents)
			if err != nil {
				logger.WarningLogger.Printf("error computing string-set : %s \n", err)
				return pr.StringSet{}
			}
			out[i] = pr.SContent{String: sset.String, Contents: v}
		}
		return pr.StringSet{String: stringset.String, Contents: out}
	}
	return pr.StringSet{}
}

// Compute the “content“ property.
func content(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	if value, ok := _value.(pr.SContent); ok {
		if value.String == "normal" {
			if computer.pseudoType != "" {
				return pr.SContent{String: "inhibit"}
			} else {
				return pr.SContent{String: "contents"}
			}
		} else if value.String == "none" {
			// gopdfgo: w ::marker „none” znaczy brak znacznika, a „normal” znacznik z list-style
			// (CSS Lists 3 § 3.1, CSS Pseudo 4 § 4.2); źródło zamieniało oba na „inhibit”, więc
			// ::marker { content: none } dalej pokazywał znacznik.
			if computer.pseudoType == "marker" {
				return pr.SContent{String: "none"}
			}
			return pr.SContent{String: "inhibit"}
		}
		props, err := contentList(computer, value.Contents)
		if err != nil {
			logger.WarningLogger.Printf("error computing content : %s\n", err)
			return pr.SContent{}
		}
		return pr.SContent{Contents: props}
	}
	return pr.SContent{}
}

// Compute the “display“ property.
// See http://www.w3.org/TR/CSS21/visuren.html#dis-pos-flo
func display(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Display)
	// gopdfgo: pudełko -webkit-box ułożone pionowo jest kontenerem blokowym z własnym kontekstem
	// formatowania (flow-root), w którym działa -webkit-line-clamp (CSS Overflow 4 § 4.3: kontener
	// line-clamp); ułożone poziomo układamy jak flex w wierszu (Compat Standard).
	if value.WebkitBox {
		if orient := computer.GetBoxOrient(); orient == "vertical" || orient == "block-axis" {
			value.Inside = pr.FlowRoot
		}
	}
	float_ := computer.specified.Float
	position := computer.specified.Position
	if (!position.Bool && (position.String == "absolute" || position.String == "fixed")) || float_ != "none" || computer.isRootElement() {
		if value == (pr.Display{Outside: pr.InlineTable}) {
			return pr.Display{Outside: pr.Block, Inside: pr.Table}
		} else if d := value.Outside; value.Inside == 0 && value.ListItem == 0 && d.HasTablePrefix() {
			return pr.Display{Outside: pr.Block, Inside: pr.Flow}
		} else if d == pr.Inline {
			if value.Has(pr.ListItem) {
				return pr.Display{Outside: pr.Block, Inside: pr.Flow, ListItem: pr.ListItem}
			} else {
				return pr.Display{Outside: pr.Block, Inside: pr.Flow}
			}
		}
	}
	// gopdfgo: dziecko kontenera flex albo siatki z wewnętrzną wartością tabelową (table-row, table-cell…)
	// jest blokowane do bloku (CSS Display 3 § 2.7: wnętrze „layout-internal” zmienia się na flow), a nie
	// opakowywane w anonimową tabelę; źródło tworzyło tabelę, więc order i align-self pudełka nie działały
	// (test WPT flexbox-with-pseudo-elements-003).
	if parent := computer.parentStyle; parent != nil && value.Inside == 0 && value.ListItem == 0 && value.Outside.HasTablePrefix() {
		if inside := parent.GetDisplay().Inside; inside == pr.Flex || inside == pr.Grid {
			return pr.Display{Outside: pr.Block, Inside: pr.Flow}
		}
	}
	return value
}

// continueValue (gopdfgo): continue: -webkit-legacy działa jak discard w pudełku display:
// -webkit-box (albo -webkit-inline-box) z -webkit-box-orient: vertical, a gdzie indziej jak auto
// (CSS Overflow 4 § 4.2, § 4.3).
func continueValue(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.String)
	if value != "-webkit-legacy" {
		return value
	}
	if display := computer.GetDisplay(); display.WebkitBox && display.Inside == pr.FlowRoot {
		return pr.String("discard")
	}
	return pr.String("auto")
}

// Compute the “float“ property.
// See http://www.w3.org/TR/CSS21/visuren.html#dis-pos-flo
func floating(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.String)
	position := computer.specified.Position
	if position.String == "absolute" || position.String == "fixed" || position.Bool /* running*/ {
		return pr.String("none")
	}
	return value
}

// interpolatedRelativeSize (gopdfgo) wyznacza larger i smaller dla rozmiaru rodzica z zakresu tablicy
// słów kluczowych (od xx-small do xx-large). Rozmiar z tablicy przechodzi na sąsiedni wpis, a rozmiar
// między wpisami na odpowiadające miejsce między sąsiednimi wpisami, w skali logarytmicznej (CSS Fonts 4
// § 2.5: między wpisami UA może interpolować). Tablicę przedłużamy o 0,8 i 1,2 skrajnych wpisów. W źródle
// rozmiar między wpisami zaokrąglał się do wpisu, więc smaller przy 10 pt dawało 9 pt (ułamek 0,9), a przy
// 10,7 pt 10,7 pt (0,995); Chromium dzieli zawsze przez 1,2 (10 pt -> 8,33 pt), interpolacja daje 8,26 pt.
func interpolatedRelativeSize(keywords []pr.Float, parent pr.Float, larger bool) (pr.Float, bool) {
	n := len(keywords)
	if n < 2 || parent < keywords[0] || parent > keywords[n-1] {
		return 0, false
	}
	extended := make([]pr.Float, 0, n+2)
	extended = append(extended, keywords[0]*0.8)
	extended = append(extended, keywords...)
	extended = append(extended, keywords[n-1]*1.2)
	i := 1
	for i < n && extended[i+1] <= parent {
		i++
	}
	t := 0.0
	if parent > extended[i] {
		t = math.Log(float64(parent/extended[i])) / math.Log(float64(extended[i+1]/extended[i]))
	}
	if larger {
		if t == 0 {
			return extended[i+1], true
		}
		return extended[i+1] * pr.Float(math.Pow(float64(extended[i+2]/extended[i+1]), t)), true
	}
	return extended[i-1] * pr.Float(math.Pow(float64(extended[i]/extended[i-1]), t)), true
}

// Compute the “font-size“ property.
func fontSize(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if in := pr.XxSmall <= value.Tag && value.Tag <= pr.XxxLarge; in {
		return pr.FontSizeKeywords[value.Tag-pr.XxSmall].ToValue()
	}

	parentFontSize := pr.InitialValues.GetFontSize().Value
	if computer.parentStyle != nil {
		parentFontSize = computer.parentStyle.GetFontSize().Value
	}

	// gopdfgo: larger i smaller przechodzą po tablicy od xx-small do xx-large; xxx-large (CSS Fonts 4
	// § 2.5) do niej nie należy, tak jak w Chromium (po xx-large mnożnik 1,2)
	stepKeywords := pr.FontSizeKeywords[:pr.XxLarge-pr.XxSmall+1]
	if value.Tag == pr.Larger || value.Tag == pr.Smaller {
		if size, ok := interpolatedRelativeSize(stepKeywords, parentFontSize, value.Tag == pr.Larger); ok {
			return size.ToValue()
		}
	}
	if value.Tag == pr.Larger {
		for _, keywordValue := range stepKeywords {
			if keywordValue > parentFontSize {
				return keywordValue.ToValue()
			}
		}
		return (parentFontSize * 1.2).ToValue()
	} else if value.Tag == pr.Smaller {
		for i := len(stepKeywords) - 1; i >= 0; i -= 1 {
			if stepKeywords[i] < parentFontSize {
				return (stepKeywords[i]).ToValue()
			}
		}
		return (parentFontSize * 0.8).ToValue()
	} else if value.Unit == pr.Perc {
		return (value.Value * parentFontSize / 100.).ToValue()
	} else if value.Calc == nil && (value.Unit == pr.Ex || value.Unit == pr.Ch || value.Unit == pr.Lh ||
		value.Unit == pr.Cap || value.Unit == pr.Ic) {
		// gopdfgo: w font-size jednostki zależne od fontu odnoszą się do fontu rodzica (CSS Values 3
		// § 5.1.1). W źródle liczono je z fontu samego elementu, którego rozmiar właśnie jest
		// wyznaczany: nieskończona rekurencja i przepełnienie stosu, czyli koniec procesu.
		if computer.parentStyle == nil {
			if value.Unit == pr.Lh {
				return (value.Value * parentFontSize * 1.2).ToValue()
			}
			return (value.Value * parentFontSize * 0.5).ToValue()
		}
		var fonts text.FontConfiguration
		if computer.textContext != nil {
			fonts = computer.textContext.Fonts()
		}
		switch value.Unit {
		case pr.Lh:
			line, _ := text.StrutLayout(computer.parentStyle, computer.textContext)
			return (value.Value * line).ToValue()
		case pr.Ch:
			return (value.Value * parentFontSize * text.CharacterRatio(computer.parentStyle, computer.cache, true, fonts)).ToValue()
		case pr.Cap:
			return (value.Value * parentFontSize * text.FontRatio(computer.parentStyle, computer.cache, text.RatioCap, fonts)).ToValue()
		case pr.Ic:
			return (value.Value * parentFontSize * text.FontRatio(computer.parentStyle, computer.cache, text.RatioIc, fonts)).ToValue()
		default:
			return (value.Value * parentFontSize * text.CharacterRatio(computer.parentStyle, computer.cache, false, fonts)).ToValue()
		}
	} else {
		return length_(computer, value, parentFontSize, true)
	}
}

// rootReference (gopdfgo) zwraca styl, do którego odnoszą się rem, rlh, rex, rch, rcap i ric. Dla elementu głównego to
// on sam, a w jego własnym font-size (dla rlh także w line-height) wartości początkowe (CSS Values 4 § 6.1.1, 6.1.2).
// Źródło podstawiało mu zawsze sam początkowy font-size: html { font-size: 20px; margin: 1rem } dawało margines
// 16px, a pozostałe jednostki kończyły układ paniką.
func (c *ComputedStyle) rootReference() pr.StyleAccessor {
	if _, isElement := c.element.(*utils.HTMLNode); !isElement || c.parentStyle != nil {
		if c.rootStyle == nil {
			return pr.InitialValues
		}
		return c.rootStyle
	}
	if slices.Contains(c.inProgress, pr.PFontSize) {
		return pr.InitialValues
	}
	if slices.Contains(c.inProgress, pr.PLineHeight) {
		own := c.Copy()
		own.SetLineHeight(pr.InitialValues.GetLineHeight())
		return own
	}
	return c
}

// rootFontRatio (gopdfgo) zwraca długość jednostki rex, rch, rcap albo ric: metrykę fontu elementu
// głównego w jego rozmiarze (CSS Values 4 § 6.1.2).
func rootFontRatio(computer *ComputedStyle, unit pr.Unit, fonts text.FontConfiguration) pr.Float {
	kind := map[pr.Unit]text.RatioKind{pr.Rex: text.RatioEx, pr.Rch: text.RatioCh, pr.Rcap: text.RatioCap, pr.Ric: text.RatioIc}[unit]
	root := computer.rootReference()
	return root.GetFontSize().Value * text.FontRatio(root, computer.cache, kind, fonts)
}

// Compute the “font-weight“ property.
func fontWeight(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.IntString)
	var out int
	switch value.String {
	case "normal":
		out = 400
	case "bold":
		out = 700
	case "bolder", "lighter":
		parentWeight := 400 // gopdfgo: element główny; w źródle html { font-weight: bolder } dawało panikę
		if computer.parentStyle != nil {
			parentWeight = computer.parentStyle.GetFontWeight().Int
		}
		out = relativeFontWeight(parentWeight, value.String == "bolder")
	default:
		out = value.Int
	}
	return pr.IntString{Int: out}
}

// relativeFontWeight (gopdfgo) liczy bolder i lighter dla dowolnej grubości rodzica według tablicy
// z CSS Fonts 4 § 2.2.1; źródło znało tylko wielokrotności 100.
func relativeFontWeight(parent int, bolder bool) int {
	switch {
	case parent < 100:
		if bolder {
			return 400
		}
		return parent
	case parent < 350:
		if bolder {
			return 400
		}
		return 100
	case parent < 550:
		if bolder {
			return 700
		}
		return 100
	case parent < 750:
		if bolder {
			return 900
		}
		return 400
	case parent < 900:
		if bolder {
			return 900
		}
		return 700
	default:
		if bolder {
			return parent
		}
		return 700
	}
}

// Compute track breadth.
func computeTrackBreadth(computer *ComputedStyle, value pr.TaggedDim) pr.TaggedDim {
	if value.Tag == pr.Auto || value.Tag == pr.MinContent || value.Tag == pr.MaxContent {
		return value
	} else {
		if value.Unit == pr.Fr {
			return value
		} else {
			// gopdfgo: -1 oznacza rozmiar fontu elementu; w źródle przekazywane było 0, więc ścieżki
			// siatki podane w em, ex, ch miały zerowy rozmiar.
			return length_(computer, value, -1, false)
		}
	}
}

// Compute track size.
func trackSize(computer *ComputedStyle, values []pr.GridSpec) []pr.GridSpec {
	var returnValues []pr.GridSpec
	for i, value := range values {
		if i%2 == 0 {
			// line name
			returnValues = append(returnValues, value)
		} else {
			// track section
			switch value := value.(type) {
			case pr.GridDims:
				returnValues = append(returnValues, computeGridDims(computer, value))
			case pr.GridRepeat:
				returnValues = append(returnValues, pr.GridRepeat{Names: trackSize(computer, value.Names), Repeat: value.Repeat})
			case pr.GridNames, pr.GridNameRepeat: // not supported here
			}
		}
	}
	return returnValues
}

// Compute the “grid-template-*“ properties.
func gridTemplate(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	values := _value.(pr.GridTemplate)
	if values.Tag == pr.None || values.Tag == pr.Subgrid {
		return values
	} else {
		return pr.GridTemplate{Names: trackSize(computer, values.Names)}
	}
}

// Compute the “grid-auto-*“ properties.
func gridAuto(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	values := _value.(pr.GridAuto)
	for i, value := range values {
		values[i] = computeGridDims(computer, value)
	}
	return values
}

func computeGridDims(computer *ComputedStyle, value pr.GridDims) pr.GridDims {
	if v1, v2, ok := value.IsMinmax(); ok {
		return pr.NewGridDimsMinmax(computeTrackBreadth(computer, v1), computeTrackBreadth(computer, v2))
	} else if v, ok := value.IsFitcontent(); ok {
		return pr.NewGridDimsFitcontent(computeTrackBreadth(computer, v).Dimension)
	}
	return pr.NewGridDimsValue(computeTrackBreadth(computer, value.V))
}

// Compute the “line-height“ property.
func lineHeight(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	var pixels pr.Float
	switch {
	case value.Tag == pr.Normal:
		return value
	case value.Unit == pr.Scalar:
		return value
	case value.Unit == pr.Perc:
		factor := value.Value / 100.
		fontSizeValue := computer.GetFontSize().Value
		pixels = factor * fontSizeValue
	default:
		pixels = length_(computer, value, -1, true).Value
	}
	return pr.Dimension{Value: pixels, Unit: pr.Px}.Tagged()
}

// Compute the “anchor“ property.
func anchor(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	// _value is either "none" or an AttrData
	attrData, ok := _value.(pr.AttrData)
	if !ok {
		return pr.String("")
	}
	if node, ok := computer.ownElement().(*utils.HTMLNode); ok {
		anchorName := node.Get(attrData.Name)
		if anchorName == "" {
			return pr.String("")
		}
		return pr.String(anchorName)
	}
	return pr.String("")
}

// Compute the “link“ property.
func link(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedString)
	if value.S == "none" {
		return pr.TaggedString{}
	} else if value.Tag == pr.Attr {
		if node, ok := computer.ownElement().(*utils.HTMLNode); ok {
			typeAttr, ok := getLinkAttribute(node, value.S, computer.baseUrl)
			if !ok {
				return pr.TaggedString{}
			}
			return typeAttr
		}
	}
	return value
}

// Return ('external', absolute_uri) or
// ('internal', unquoted_fragment_id) or false
func getLinkAttribute(element *utils.HTMLNode, attrName string, baseUrl string) (pr.TaggedString, bool) {
	attrValue := strings.TrimSpace(element.Get(attrName))
	if strings.HasPrefix(attrValue, "#") && len(attrValue) > 1 {
		// Do not require a baseUrl when the value is just a fragment.
		unescaped := utils.Unquote(attrValue[1:])
		return pr.TaggedString{Tag: pr.Internal, S: unescaped}, true
	}

	uri := element.GetUrlAttribute(attrName, baseUrl, true)
	if uri == "" {
		return pr.TaggedString{}, false
	}
	if baseUrl != "" {
		parsed, err := url.Parse(uri)
		if err != nil {
			logger.WarningLogger.Println(err)
			return pr.TaggedString{}, false
		}
		baseParsed, err := url.Parse(baseUrl)
		if err != nil {
			logger.WarningLogger.Println(err)
			return pr.TaggedString{}, false
		}
		if parsed.Scheme == baseParsed.Scheme && parsed.Host == baseParsed.Host && parsed.Path == baseParsed.Path && parsed.RawQuery == baseParsed.RawQuery {
			// Compare with fragments removed
			return pr.TaggedString{Tag: pr.Internal, S: parsed.Fragment}, true
		}
	}
	return pr.TaggedString{Tag: pr.External, S: uri}, true
}

// Compute the “lang“ property.
func lang(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedString)
	if value.Tag == pr.None {
		return pr.TaggedString{}
	}
	if node, ok := computer.ownElement().(*utils.HTMLNode); ok && value.Tag == pr.Attr {
		s := node.Get(value.S)
		if s == "" {
			return pr.TaggedString{}
		}
		return pr.TaggedString{S: s}
	}
	return pr.TaggedString{S: value.S}
}

// quotes (gopdfgo) oblicza quotes: match-parent (CSS Content 3 § 4.1) jako cudzysłowy rodzica.
// Gdy rodzic ma auto, jego cudzysłowy dobiera się według jego języka tak jak przy
// generowaniu treści (boxes.quoteLanguage): element z własnym atrybutem lang bierze
// cudzysłowy języka swojego rodzica.
func quotes(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Quotes)
	if value.Tag != pr.MatchParent {
		return value
	}
	if computer.parentStyle == nil {
		return pr.Quotes{Tag: pr.Auto}
	}
	parentQuotes := computer.parentStyle.GetQuotes()
	if parentQuotes.Tag != pr.Auto {
		return parentQuotes
	}
	language := computer.parentStyle.GetLang().S
	if node, ok := computer.ownElement().(*utils.HTMLNode); ok && node != nil {
		parent := node.Parent
		if computer.pseudoType != "" {
			parent = (*html.Node)(node)
		}
		langOf := func(n *html.Node) (string, bool) {
			for _, attr := range n.Attr {
				if attr.Key == "lang" {
					return attr.Val, true
				}
			}
			return "", false
		}
		if parent != nil {
			if _, has := langOf(parent); has {
				language = ""
				for n := parent.Parent; n != nil; n = n.Parent {
					if lang, has := langOf(n); has {
						language = lang
						break
					}
				}
			}
		}
	}
	open, close := text.GetLangQuotes(language)
	return pr.Quotes{Open: open, Close: close}
}

// Compute the “tab-size“ property.
func tabSize(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Unit == pr.Scalar {
		return value
	}
	return length_(computer, value, -1, false)
}

// Compute the “transform“ property.
func transforms(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Transforms)
	result := make(pr.Transforms, len(value))
	for index, tr := range value {
		if tr.Kind == pr.Translate {
			tr.Dimensions = _lengthOrPercentageTuple2(computer, tr.Dimensions)
		}
		result[index] = tr
	}
	return result
}

// gopdfgo: długości cieni box-shadow sprowadzone do pikseli.
func boxShadows(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.BoxShadows)
	result := make(pr.BoxShadows, len(value))
	for index, shadow := range value {
		for _, d := range [...]*pr.Dimension{&shadow.X, &shadow.Y, &shadow.Blur, &shadow.Spread} {
			*d = length_(computer, d.Tagged(), -1, true).Dimension
		}
		result[index] = shadow
	}
	return result
}

// gopdfgo: długości funkcji filtra (blur(), drop-shadow()) sprowadzone do pikseli (Filter Effects 1 § 5:
// wartość obliczona to lista z długościami bezwzględnymi); kolor cienia zostaje, currentColor
// rozwiązuje rysowanie.
func filters(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Filters)
	if len(value) == 0 {
		return value
	}
	result := make(pr.Filters, len(value))
	for index, f := range value {
		switch f.Name {
		case "blur":
			f.Length = length_(computer, f.Length.Tagged(), -1, true).Dimension
		case "drop-shadow":
			for _, d := range [...]*pr.Dimension{&f.Shadow.X, &f.Shadow.Y, &f.Shadow.Blur} {
				*d = length_(computer, d.Tagged(), -1, true).Dimension
			}
		}
		result[index] = f
	}
	return result
}

// gopdfgo: długości kształtu clip-path sprowadzone do pikseli; procenty zostają. Promienie
// closest-side i farthest-side (jednostka Scalar, zob. pr.ClipPath) zostają bez zmian.
func clipPath(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.ClipPath)
	if len(value.Args) == 0 {
		return value
	}
	args := make([]pr.Dimension, len(value.Args))
	for i, d := range value.Args {
		if d.Unit == pr.Scalar && d.Value < 0 {
			args[i] = d
			continue
		}
		args[i] = length_(computer, d.Tagged(), -1, false).Dimension
	}
	value.Args = args
	return value
}

// Compute the “vertical-align“ property.
func verticalAlign(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	var out pr.TaggedDim
	switch value.Tag {
	case pr.Baseline, pr.Middle, pr.TextTop, pr.TextBottom, pr.Top, pr.Bottom:
		out.Tag = value.Tag
	// gopdfgo: przesunięcie domyślne z CSS Inline 3 § 4.2.3: jedna trzecia (super) i jedna piąta (sub)
	// rozmiaru pisma rodzica (ADR 0042). Źródło brało ±0,5 em własnego rozmiaru (jak Pango), więc indeks
	// dolny schodził dwa razy niżej i wiersze z m³, Q₁ były wyższe niż w przeglądarkach; Chromium
	// dodaje do wartości z normy 1 px.
	case pr.Super, pr.Sub:
		parentSize := computer.GetFontSize().Value
		if computer.parentStyle != nil {
			parentSize = computer.parentStyle.GetFontSize().Value
		}
		out.Unit = pr.Scalar
		if value.Tag == pr.Super {
			out.Value = parentSize / 3
		} else {
			out.Value = -parentSize / 5
		}
	default:
		out.Unit = pr.Scalar
		if value.Unit == pr.Perc {
			height, _ := text.StrutLayout(computer, computer.textContext)
			out.Value = height * value.Value / 100
		} else {
			out.Value = length_(computer, value, -1, true).Value
		}
	}
	return out
}

// gopdfgo: wartość wewnętrzna "-internal-center" z arkusza przeglądarki dla th. Według HTML
// (Rendering § 15.3.9) komórka nagłówkowa jest wyśrodkowana tylko wtedy, gdy text-align rodzica
// ma wartość początkową; inaczej dziedziczy wyrównanie. W źródle th nie było środkowane wcale.
// Obsługuje obie właściwości skrótu text-align (text-align-all i text-align-last).
func textAlignAll(computer *ComputedStyle, name pr.KnownProp, value pr.CssProperty) pr.CssProperty {
	if s, ok := value.(pr.String); ok && s == "-internal-center" {
		if parent := computer.parentStyle; parent != nil && parent.GetTextAlignAll() != "start" {
			if name == pr.PTextAlignLast {
				return parent.GetTextAlignLast()
			}
			return parent.GetTextAlignAll()
		}
		return pr.String("center")
	}
	return value
}

// Compute the “word-spacing“ property.
func wordSpacing(computer *ComputedStyle, name pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Tag == pr.Normal {
		return pr.TaggedDim{}
	}
	return length_(computer, value, -1, false)
}

// perspective (gopdfgo): none albo długość w pikselach (CSS Transforms 2 § 7).
func perspective(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.TaggedDim)
	if value.Tag == pr.None {
		return value
	}
	return length_(computer, value, -1, true)
}

// colorProperty (gopdfgo): barwa względna albo color-mix() z currentColor we właściwości color
// liczona z koloru rodzica (CSS Color 4 § 6.4, CSS Color 5 § 4.2).
func colorProperty(computer *ComputedStyle, _ pr.KnownProp, _value pr.CssProperty) pr.CssProperty {
	value := _value.(pr.Color)
	if value.Type != pr.CurrentColor.Type {
		return value
	}
	parent, _ := pr.InitialValues[pr.PColor].(pr.Color)
	if computer.parentStyle != nil {
		parent = computer.parentStyle.GetColor()
	}
	return value.ResolveCurrentColor(parent)
}
