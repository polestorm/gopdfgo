package validation

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/logger"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"

	pa "github.com/polestorm/gopdfgo/internal/webrender/css/parser"
	pr "github.com/polestorm/gopdfgo/internal/webrender/css/properties"
	"github.com/polestorm/gopdfgo/internal/webrender/css/selector"
)

// Expand shorthands and validate property values.
// See http://www.w3.org/TR/CSS21/propidx.html and various CSS3 modules.

// :copyright: Copyright 2011-2014 Simon Sapin and contributors, see AUTHORS.
// :license: BSD, see LICENSE for details.

const proprietaryPrefix = "-weasy-"

var (
	ErrInvalidValue = errors.New("invalid or unsupported values for a known CSS property")

	LENGTHUNITS = map[string]pr.Unit{"ex": pr.Ex, "em": pr.Em, "ch": pr.Ch, "rem": pr.Rem, "lh": pr.Lh, "rlh": pr.Rlh, "px": pr.Px, "pt": pr.Pt, "pc": pr.Pc, "in": pr.In, "cm": pr.Cm, "mm": pr.Mm, "q": pr.Q,
		"vw": pr.Vw, "vh": pr.Vh, "vmin": pr.Vmin, "vmax": pr.Vmax,
		"cap": pr.Cap, "ic": pr.Ic, "rex": pr.Rex, "rch": pr.Rch, "rcap": pr.Rcap, "ric": pr.Ric} // gopdfgo: CSS Values 4 § 6.1
	AngleUnits = map[string]pr.Unit{"rad": pr.Rad, "turn": pr.Turn, "deg": pr.Deg, "grad": pr.Grad}
	// keyword -> (open, insert)
	contentQuoteKeywords = map[string]pr.Quote{
		"open-quote":     {Open: true, Insert: true},
		"close-quote":    {Open: false, Insert: true},
		"no-open-quote":  {Open: true, Insert: false},
		"no-close-quote": {Open: false, Insert: false},
	}

	zeroPercent    = pr.PercToD(0)
	fiftyPercent   = pr.PercToD(50)
	hundredPercent = pr.PercToD(100)

	backgroundPositionsPercentages = map[string]pr.Dimension{
		"top":    zeroPercent,
		"left":   zeroPercent,
		"center": fiftyPercent,
		"bottom": hundredPercent,
		"right":  hundredPercent,
	}

	// http://drafts.csswg.org/csswg/css3-values/#angles
	// 1<unit> is this many radians.
	ANGLETORADIANS = map[pr.Unit]utils.Fl{
		pr.Rad:  1,
		pr.Turn: 2 * math.Pi,
		pr.Deg:  math.Pi / 180,
		pr.Grad: math.Pi / 200,
	}

	// http://drafts.csswg.org/csswg/css-values/#resolution
	RESOLUTIONTODPPX = map[string]utils.Fl{
		"dppx": 1,
		"dpi":  utils.Fl(1 / pr.LengthsToPixels[pr.In]),
		"dpcm": utils.Fl(1 / pr.LengthsToPixels[pr.Cm]),
	}

	couplesLigatures = [][]string{
		{"common-ligatures", "no-common-ligatures"},
		{"historical-ligatures", "no-historical-ligatures"},
		{"discretionary-ligatures", "no-discretionary-ligatures"},
		{"contextual", "no-contextual"},
	}
	couplesNumeric = [][]string{
		{"lining-nums", "oldstyle-nums"},
		{"proportional-nums", "tabular-nums"},
		{"diagonal-fractions", "stacked-fractions"},
		{"ordinal"},
		{"slashed-zero"},
	}

	couplesEastAsian = [][]string{
		{"jis78", "jis83", "jis90", "jis04", "simplified", "traditional"},
		{"full-width", "proportional-width"},
		{"ruby"},
	}

	allLigaturesValues = utils.Set{}
	allNumericValues   = utils.Set{}
	allEastAsianValues = utils.Set{}

	// yes/no validators for non-shorthand properties
	// Maps property names to functions taking a property name and a value list,
	// returning a value or None for invalid.
	// Also transform values: keyword and URLs are returned as strings.
	// For properties that take a single value, that value is returned by itself
	// instead of a list.
	validators = [...]validator{
		pr.PAppearance:              appearance,
		pr.PBackgroundAttachment:    backgroundAttachment,
		pr.PBackgroundColor:         otherColors,
		pr.PBorderTopColor:          otherColors,
		pr.PBorderRightColor:        otherColors,
		pr.PBorderBottomColor:       otherColors,
		pr.PBorderLeftColor:         otherColors,
		pr.PColumnRuleColor:         otherColors,
		pr.PTextDecorationColor:     otherColors,
		pr.POutlineColor:            outlineColor,
		pr.PBorderCollapse:          borderCollapse,
		pr.PEmptyCells:              emptyCells,
		pr.PTransformOrigin:         transformOrigin,
		pr.PObjectPosition:          objectPosition,
		pr.PBackgroundPosition:      backgroundPosition,
		pr.PBackgroundRepeat:        backgroundRepeat,
		pr.PBackgroundSize:          backgroundSize,
		pr.PBackgroundClip:          backgroundClip,
		pr.PBackgroundOrigin:        box,
		pr.PBorderSpacing:           borderSpacing,
		pr.PBorderTopRightRadius:    borderCornerRadius,
		pr.PBorderBottomRightRadius: borderCornerRadius,
		pr.PBorderBottomLeftRadius:  borderCornerRadius,
		pr.PBorderTopLeftRadius:     borderCornerRadius,
		pr.PBorderTopStyle:          borderStyle,
		pr.PBorderRightStyle:        borderStyle,
		pr.PBorderLeftStyle:         borderStyle,
		pr.PBorderBottomStyle:       borderStyle,
		pr.PColumnRuleStyle:         borderStyle,
		pr.PBreakBefore:             breakBeforeAfter,
		pr.PBreakAfter:              breakBeforeAfter,
		pr.PBreakInside:             breakInside,
		pr.PBoxDecorationBreak:      boxDecorationBreak,
		pr.PMarginBreak:             marginBreak,
		pr.PPage:                    page,
		pr.PBleedLeft:               bleed,
		pr.PBleedRight:              bleed,
		pr.PBleedTop:                bleed,
		pr.PBleedBottom:             bleed,
		pr.PMarks:                   marks,
		pr.POutlineStyle:            outlineStyle,
		pr.PBorderTopWidth:          borderWidth,
		pr.PBorderRightWidth:        borderWidth,
		pr.PBorderLeftWidth:         borderWidth,
		pr.PBorderBottomWidth:       borderWidth,
		pr.PBorderImageSlice:        borderImageSlice,
		pr.PBorderImageWidth:        borderImageWidth,
		pr.PBorderImageOutset:       borderImageOutset,
		pr.PBorderImageRepeat:       borderImageRepeat,
		pr.PMaskBorderSlice:         borderImageSlice,
		pr.PMaskBorderWidth:         borderImageWidth,
		pr.PMaskBorderOutset:        borderImageOutset,
		pr.PMaskBorderRepeat:        borderImageRepeat,
		pr.PMaskBorderMode:          maskBorderMode,
		pr.PColumnRuleWidth:         borderWidth,
		pr.POutlineWidth:            borderWidth,
		pr.POutlineOffset:           outlineOffset,
		pr.PContain:                 contain,
		pr.PAspectRatio:             aspectRatio,
		pr.PBoxShadow:               boxShadow,
		pr.PTextShadow:              textShadow,
		pr.PColumnWidth:             columnWidth,
		pr.PColumnSpan:              columnSpan,
		pr.PBoxSizing:               boxSizing,
		pr.PCaptionSide:             captionSide,
		pr.PClear:                   clear,
		pr.PClip:                    clip,
		pr.PTop:                     lengthOrAuto,
		pr.PRight:                   lengthOrAuto,
		pr.PLeft:                    lengthOrAuto,
		pr.PBottom:                  lengthOrAuto,
		pr.PMarginTop:               lengthOrAuto,
		pr.PMarginRight:             lengthOrAuto,
		pr.PMarginBottom:            lengthOrAuto,
		pr.PMarginLeft:              lengthOrAuto,
		pr.PTextUnderlineOffset:     lengthOrAuto,
		pr.PHeight:                  widthHeight,
		pr.PWidth:                   widthHeight,
		pr.PColumnFill:              columnFill,
		pr.PDirection:               direction,
		pr.PDisplay:                 display,
		pr.PFloat:                   float,
		pr.PFontFamily:              fontFamily,
		pr.PFontKerning:             fontKerning,
		pr.PFontLanguageOverride:    fontLanguageOverride,
		pr.PFontVariantLigatures:    fontVariantLigatures,
		pr.PFontVariantPosition:     fontVariantPosition,
		pr.PFontVariantCaps:         fontVariantCaps,
		pr.PFontVariantNumeric:      fontVariantNumeric,
		pr.PFontFeatureSettings:     fontFeatureSettings,
		pr.PFontVariantAlternates:   fontVariantAlternates,
		pr.PFontVariantEastAsian:    fontVariantEastAsian,
		pr.PFontVariationSettings:   fontVariationSettings,
		pr.PFontStyle:               fontStyle,
		pr.PFontStretch:             fontStretch,
		pr.PFontWeight:              fontWeight,
		pr.PFootnoteDisplay:         footnoteDisplay,
		pr.PFootnotePolicy:          footnotePolicy,
		pr.PImageResolution:         imageResolution,
		pr.PLetterSpacing:           spacing,
		pr.PWordSpacing:             wordSpacing,
		pr.PLineHeight:              lineHeight,
		pr.PListStylePosition:       listStylePosition,
		pr.PListStyleType:           listStyleType,
		pr.PPaddingTop:              lengthOrPercentage,
		pr.PPaddingRight:            lengthOrPercentage,
		pr.PPaddingBottom:           lengthOrPercentage,
		pr.PPaddingLeft:             lengthOrPercentage,
		pr.PMinWidth:                minWidthHeight,
		pr.PMinHeight:               minWidthHeight,
		pr.PMaxWidth:                maxWidthHeight,
		pr.PMaxHeight:               maxWidthHeight,
		pr.POpacity:                 opacity,
		pr.PZIndex:                  zIndex,
		pr.POrphans:                 orphansWidows,
		pr.PWidows:                  orphansWidows,
		pr.PColumnCount:             columnCount,
		pr.POverflow:                overflow,
		pr.PPosition:                position,
		pr.PQuotes:                  quotes,
		pr.PTableLayout:             tableLayout,
		pr.PTextAlignAll:            textAlignAll,
		pr.PTextAlignLast:           textAlignLast,
		pr.PTextDecorationLine:      textDecorationLine,
		pr.PTextDecorationStyle:     textDecorationStyle,
		pr.PTextDecorationThickness: textDecorationThickness,
		pr.PTextIndent:              textIndent,
		pr.PTextTransform:           textTransform,
		pr.PVerticalAlign:           verticalAlign,
		pr.PVisibility:              visibility,
		pr.PWhiteSpace:              whiteSpace,
		pr.POverflowWrap:            overflowWrap,
		pr.PImageRendering:          imageRendering,
		pr.PImageOrientation:        imageOrientation,
		pr.PSize:                    size,
		pr.PTabSize:                 tabSize,
		pr.PHyphens:                 hyphens,
		pr.PHyphenateCharacter:      hyphenateCharacter,
		pr.PHyphenateLimitZone:      hyphenateLimitZone,
		pr.PHyphenateLimitChars:     hyphenateLimitChars,
		pr.PLang:                    lang,
		pr.PBookmarkLevel:           bookmarkLevel,
		pr.PBookmarkState:           bookmarkState,
		pr.PObjectFit:               objectFit,
		pr.PTextOverflow:            textOverflow,
		pr.PFlexBasis:               flexBasis,
		pr.PFlexDirection:           flexDirection,
		pr.PFlexGrow:                flexGrowShrink,
		pr.PFlexShrink:              flexGrowShrink,
		pr.POrder:                   order,
		pr.PColumnGap:               gap,
		pr.PRowGap:                  gap,
		pr.PFlexWrap:                flexWrap,
		pr.PAlignContent:            alignContent,
		pr.PAlignItems:              alignItems,
		pr.PAlignSelf:               alignSelf,
		pr.PJustifyContent:          justifyContent,
		pr.PJustifyItems:            justifyItems,
		pr.PJustifySelf:             justifySelf,
		pr.PAnchor:                  anchor,
		pr.PBlockEllipsis:           blockEllipsis,
		pr.PContinue:                continue_,
		pr.PMaxLines:                maxLines,
		pr.PWordBreak:               wordBreak,
		pr.PLineBreak:               lineBreak,
		pr.PFontSizeAdjust:          fontSizeAdjust,
		pr.PTextJustify:             textJustify,
		pr.PWrapInside:              wrapInside,
		pr.PBoxOrient:               boxOrient,
		pr.PPageOrientation:         pageOrientation,
		pr.PTranslate:               translateProperty, // gopdfgo: CSS Transforms 2 § 5.1
		pr.PRotate:                  rotateProperty,
		pr.PBackfaceVisibility:      backfaceVisibility,
		pr.PTransformStyle:          transformStyle,
		pr.PPerspective:             perspectiveProperty,
		pr.PPerspectiveOrigin:       perspectiveOrigin,
		pr.PScale:                   scaleProperty,
		pr.PWhiteSpaceTrim:          whiteSpaceTrim,
		pr.PBackgroundBlendMode:     backgroundBlendMode,
		pr.PClipPath:                clipPath,
		pr.PFilter:                  filter,
		pr.PMixBlendMode:            mixBlendMode,
		pr.PIsolation:               isolation,
		pr.PHyphenateLimitLines:     hyphenateLimitLines,
		pr.PWordSpaceTransform:      wordSpaceTransform,
		pr.PTextAutospace:           textAutospace,
		pr.PTextWrapMode:            textWrapMode,
		pr.PTextWrapStyle:           textWrapStyle,
		pr.PFontSynthesisWeight:     fontSynthesisAutoNone,
		pr.PFontSynthesisStyle:      fontSynthesisStyle,
		pr.PFontSynthesisSmallCaps:  fontSynthesisAutoNone,
		pr.PFontSynthesisPosition:   fontSynthesisAutoNone,
		pr.PWebkitTextFillColor:     otherColors, // gopdfgo
		pr.PGridAutoColumns:         gridAuto,
		pr.PGridAutoRows:            gridAuto,
		pr.PGridAutoFlow:            gridAutoFlow,
		pr.PGridTemplateColumns:     gridTemplate,
		pr.PGridTemplateRows:        gridTemplate,
		pr.PGridTemplateAreas:       gridTemplateAreas,
		pr.PGridRowStart:            gridLine,
		pr.PGridColumnStart:         gridLine,
		pr.PGridRowEnd:              gridLine,
		pr.PGridColumnEnd:           gridLine,
	}
	validatorsError = map[pr.KnownProp]validatorError{
		pr.PBackgroundImage:   backgroundImage,
		pr.PBorderImageSource: borderImageSource,
		pr.PMaskBorderSource:  borderImageSource,
		pr.PListStyleImage:    listStyleImage,
		pr.PContent:           content,
		pr.PCounterIncrement:  counterIncrement,
		pr.PCounterReset:      counterReset,
		pr.PCounterSet:        counterReset,
		pr.PFontSize:          fontSize,
		pr.PBookmarkLabel:     bookmarkLabel,
		pr.PTransform:         transform,
		pr.PStringSet:         stringSet,
		pr.PLink:              link,
	}

	// regroup the two cases (with error or without error)
	allValidators = pr.NewSetK(pr.PColor) // special case because of inherited

	proprietary = utils.NewSet(
		"anchor",
		"link",
		"lang",
	)
	unstable = utils.NewSet(
		"transform-origin",
		"size",
		"hyphens",
		"hyphenate-character",
		"hyphenate-limit-zone",
		"hyphenate-limit-chars",
		"bookmark-label",
		"bookmark-level",
		"bookmark-state",
		"string-set",
		"column-rule-color",
		"column-rule-style",
		"column-rule-width",
		"column-width",
		"column-span",
		"column-gap",
		"column-fill",
		"column-count",
		"bleed-left",
		"bleed-right",
		"bleed-top",
		"bleed-bottom",
		"marks",
		"continue",
		"max-lines",
	)
)

func init() {
	for _, couple := range couplesLigatures {
		for _, cc := range couple {
			allLigaturesValues[cc] = utils.Has
		}
	}
	for _, couple := range couplesNumeric {
		for _, cc := range couple {
			allNumericValues[cc] = utils.Has
		}
	}
	for _, couple := range couplesEastAsian {
		for _, cc := range couple {
			allEastAsianValues[cc] = utils.Has
		}
	}
	for name, v := range validators {
		if v != nil {
			allValidators.Add(pr.KnownProp(name))
		}
	}
	for name := range validatorsError {
		allValidators.Add(name)
	}
}

type Token = pa.Token

type (
	validator      func(tokens []Token, baseUrl string) pr.CssProperty // dont support var(), attr()
	validatorError func(tokens []Token, baseUrl string) (pr.CssProperty, error)
)

// ValidateKnown validate one known, non shortand, property.
func ValidateKnown(name pr.KnownProp, tokens []Token, baseUrl string) (out pr.DeclaredValue, err error) {
	if name == pr.PColor { // special case to handle inherit
		return color(tokens, ""), nil
	}

	var value pr.CssProperty
	if function := validators[name]; function != nil {
		value = function(tokens, baseUrl)
	} else if functionE := validatorsError[name]; functionE != nil {
		value, err = functionE(tokens, baseUrl)
	}
	return value, err
}

func Validate(key pr.PropKey, tokens []Token) (pr.DeclaredValue, error) {
	out, err := validateNonShorthand("", key.String(), tokens, false)
	return out.property, err
}

// Default validator for non-shorthand pr.
// required = false
func validateNonShorthand(baseUrl string, name string, tokens []pa.Token, required bool) (out namedProperty, err error) {
	if strings.HasPrefix(name, "--") { // variable
		// can't validate variables contents before substitution
		return namedProperty{
			name:     pr.PropKey{Var: name},
			property: pr.RawTokens(tokens),
		}, nil
	}

	prop := pr.PropsFromNames[name]
	if !required && !pr.KnownProperties.Has(prop) {
		return out, errors.New("unknown property")
	}

	if isSupported := allValidators.Has(prop); !required && !isSupported {
		return out, fmt.Errorf("property %s not supported yet", name)
	}

	for _, token := range tokens {
		if HasVar(token) {
			// Found CSS variable, return pending-substitution values.
			return namedProperty{name: pr.PropKey{KnownProp: prop}, property: pr.RawTokens(tokens)}, nil
		}
	}

	var value pr.DeclaredValue
	keyword := getSingleKeyword(tokens)
	if keyword == "initial" || keyword == "inherit" {
		value = pr.NewDefaultValue(keyword)
	} else {
		value, err = ValidateKnown(prop, tokens, baseUrl)
		if err != nil {
			return out, err
		}
		if value == nil {
			return out, errors.New("invalid value (nil function return)")
		}
	}

	return namedProperty{name: pr.PropKey{KnownProp: prop}, property: value}, nil
}

// Not applicable to the print media
var notPrintMedia = utils.NewSet(
	// Aural media
	"azimuth",
	"cue",
	"cue-after",
	"cue-before",
	"elevation",
	"pause",
	"pause-after",
	"pause-before",
	"pitch-range",
	"pitch",
	"play-during",
	"richness",
	"speak-header",
	"speak-numeral",
	"speak-punctuation",
	"speak",
	"speech-rate",
	"stress",
	"voice-family",
	"volume",
	// Animations, transitions, timelines
	"animation",
	"animation-composition",
	"animation-delay",
	"animation-direction",
	"animation-duration",
	"animation-fill-mode",
	"animation-iteration-count",
	"animation-name",
	"animation-play-state",
	"animation-range",
	"animation-range-end",
	"animation-range-start",
	"animation-timeline",
	"animation-timing-function",
	"timeline-scope",
	"transition",
	"transition-delay",
	"transition-duration",
	"transition-property",
	"transition-timing-function",
	"view-timeline",
	"view-timeline-axis",
	"view-timeline-inset",
	"view-timeline-name",
	"view-transition-name",
	"will-change",
	// Dynamic and interactive
	"caret",
	"caret-color",
	"caret-shape",
	"cursor",
	"field-sizing",
	"pointer-events",
	"resize",
	"touch-action",
	// Browser viewport scrolling
	"overscroll-behavior",
	"overscroll-behavior-block",
	"overscroll-behavior-inline",
	"overscroll-behavior-x",
	"overscroll-behavior-y",
	"scroll-behavior",
	"scroll-margin",
	"scroll-margin-block",
	"scroll-margin-block-end",
	"scroll-margin-block-start",
	"scroll-margin-bottom",
	"scroll-margin-inline",
	"scroll-margin-inline-end",
	"scroll-margin-inline-start",
	"scroll-margin-left",
	"scroll-margin-right",
	"scroll-margin-top",
	"scroll-padding",
	"scroll-padding-block",
	"scroll-padding-block-end",
	"scroll-padding-block-start",
	"scroll-padding-bottom",
	"scroll-padding-inline",
	"scroll-padding-inline-end",
	"scroll-padding-inline-start",
	"scroll-padding-left",
	"scroll-padding-right",
	"scroll-padding-top",
	"scroll-snap-align",
	"scroll-snap-stop",
	"scroll-snap-type",
	"scroll-timeline",
	"scroll-timeline-axis",
	"scroll-timeline-name",
	"scrollbar-color",
	"scrollbar-gutter",
	"scrollbar-width",
)

// Declaration is the input form of a CSS property,
// possibly containing variables.
type Declaration struct {
	Name  pr.PropKey
	Value pr.DeclaredValue

	// Shortand is not zero for shortands containing 'var()' tokens, waiting to be expanded and validated
	// In this case, [Value] is [pr.RawTokens] and refers to the associate shorthand, not to the expanded [Name]
	Shortand pr.Shortand

	Important bool
}

type KeyedDeclarations struct {
	Selector     selector.SelectorGroup
	Declarations []Declaration
	// Raw (gopdfgo) to wszystkie deklaracje reguły w postaci nieprzetworzonej, także te, których
	// walidacja HTML nie zna (fill, stroke…). Korzysta z nich kaskada SVG osadzonego w HTML (SVG 2 § 6:
	// arkusze dokumentu dotyczą elementów SVG), która operuje na wartościach tekstowych.
	Raw []pa.Declaration
}

// RawDeclaration (gopdfgo) to deklaracja z arkusza dokumentu w postaci tekstowej, przekazywana
// kaskadzie SVG osadzonego w HTML; User mówi, że pochodzi z arkusza użytkownika (nie autora).
type RawDeclaration struct {
	Name, Value     string
	Important, User bool
}

var (
	pos11 = pa.Pos{Line: 1, Column: 1}
	colon = pa.NewLiteral(":", pos11)
)

// See PreprocessDeclarationsPrelude
func PreprocessDeclarations(baseUrl string, declarations []pa.Compound) []Declaration {
	tmp, _ := PreprocessDeclarationsPrelude(baseUrl, declarations, nil)
	return tmp[0].Declarations
}

// PreprocessDeclarationsPrelude filter unsupported properties or parsing errors,
// and expand shortand properties.
//
// Properties containing var() tokens are not validated yet.
// Shortand containing var() tokens are not expanded.
//
// Log a warning for every ignored declaration.
//
// If [prelude] is nil, the returned error is always nil.
// The returned slice is never empty, and has always length 1 if [prelude] is nil.
func PreprocessDeclarationsPrelude(baseURL string, declarations []pa.Compound, prelude []pa.Token) ([]KeyedDeclarations, error) {
	// Compile list of selectors.
	var selectors selector.SelectorGroup
	if prelude != nil {
		// Handle & selector in non-nested rule. MDN explains that & is
		// then equivalent to :scope, and :scope is equivalent to :root
		// as we don’t support :scope yet.
		originalPrelude := prelude
		prelude = []Token{}
		for _, token := range originalPrelude {
			if pa.IsLiteral(token, "&") {
				prelude = append(prelude, colon, pa.NewIdent("root", pos11))
			} else {
				prelude = append(prelude, token)
			}
		}
		var err error
		selectors, err = selector.ParseGroup(pa.Serialize(prelude))
		if err != nil {
			return nil, err
		}
	}

	// Yield declarations.
	is := pa.NewFunctionBlock(pos11, "is", prelude)
	var (
		out      []KeyedDeclarations
		ownDecls []Declaration
		rawDecls []pa.Declaration
	)
	for _, declaration := range expandLogical(declarations) {
		if errToken, ok := declaration.(pa.ParseError); ok {
			logger.WarningLogger.Printf("Error: %s \n", errToken.Message)
		}

		if declaration, ok := declaration.(pa.QualifiedRule); ok {
			// Nested rule.
			if prelude == nil {
				continue
			}
			// gopdfgo: blok bez selektora wewnątrz reguły („div { {color: red} }”)
			// nie jest regułą zagnieżdżoną, tylko błędem (CSS 2.1 § 4.1.7,
			// CSS Nesting § 2); źródło stosowało jego deklaracje do rodzica
			if len(pa.RemoveWhitespace(declaration.Prelude)) == 0 {
				continue
			}
			hasNesting := false
			// Replace & selector by parent.
			var declarationPrelude []Token
			for _, token := range declaration.Prelude {
				if pa.IsLiteral(token, "&") {
					hasNesting = true
					declarationPrelude = append(declarationPrelude, colon, is)
				} else {
					declarationPrelude = append(declarationPrelude, token)
				}
			}
			if !hasNesting {
				// No & selector, prepend parent.
				declarationPrelude = append([]Token{colon, is, pa.NewWhitespace(" ", pos11)},
					declaration.Prelude...)
			}
			// gopdfgo: deklaracje stojące przed regułą zagnieżdżoną są w kaskadzie przed nią,
			// a stojące za nią po niej (CSS Nesting 1 § 4, kolejność w dokumencie); wcześniej
			// wszystkie deklaracje rodzica trafiały za reguły zagnieżdżone i z nimi wygrywały
			if len(ownDecls) != 0 || len(rawDecls) != 0 {
				out = append(out, KeyedDeclarations{Selector: selectors, Declarations: ownDecls, Raw: rawDecls})
				ownDecls, rawDecls = nil, nil
			}
			contents, err := PreprocessDeclarationsPrelude(baseURL, pa.ParseBlocksContents(declaration.Content, false),
				declarationPrelude)
			if err != nil {
				// gopdfgo: błędna reguła zagnieżdżona odpada sama, bez
				// unieważniania reguły, w której stoi (CSS Nesting § 2)
				logger.WarningLogger.Printf("Invalid or unsupported nested selector '%s', %s \n", pa.Serialize(declaration.Prelude), err)
				continue
			}
			out = append(out, contents...)
		}

		declaration, ok := declaration.(pa.Declaration)
		if !ok {
			continue
		}
		if prelude != nil {
			rawDecls = append(rawDecls, declaration)
		}

		name := declaration.Name
		if !strings.HasPrefix(name, "--") { // check for non variable, case insensitive
			name = utils.AsciiLower(declaration.Name)
		}

		validationError := func(reason string) {
			logger.WarningLogger.Printf("Ignored `%s:%s` , %s. \n", declaration.Name, pa.Serialize(declaration.Value), reason)
		}

		if _, in := notPrintMedia[name]; in {
			validationError("the property does not apply for the print media")
			continue
		}

		// gopdfgo: dawne nazwy właściwości odstępów siatki są aliasami
		// (CSS Box Alignment 3 § 8.4); źródło odrzucało je jako nieznane
		switch name {
		case "grid-gap":
			name = "gap"
		case "grid-row-gap":
			name = "row-gap"
		case "grid-column-gap":
			name = "column-gap"
		case "-webkit-box-orient": // gopdfgo: zob. boxOrient
			name = "box-orient"
		}

		if strings.HasPrefix(name, proprietaryPrefix) {
			unprefixedName := strings.TrimPrefix(name, proprietaryPrefix)
			if _, in := proprietary[unprefixedName]; in {
				name = unprefixedName
			} else if _, in := unstable[unprefixedName]; in {
				logger.WarningLogger.Printf("Deprecated `%s:%s`, prefixes on unstable attributes are deprecated, use `%s` instead. \n",
					declaration.Name, pa.Serialize(declaration.Value), unprefixedName)
				name = unprefixedName
			} else {
				logger.WarningLogger.Printf("Ignored `%s:%s`,prefix on this attribute is not supported, use `%s` instead. \n",
					declaration.Name, pa.Serialize(declaration.Value), unprefixedName)
				continue
			}
		}

		// gopdfgo: -webkit-line-clamp jest skrótem z normy (CSS Overflow 4 § 4.3), mimo przedrostka
		if strings.HasPrefix(name, "-") && !strings.HasPrefix(name, "--") && name != "-webkit-line-clamp" {
			validationError("prefixed selectors are ignored")
			continue
		}

		tokens := pa.RemoveWhitespace(declaration.Value)

		// Having no tokens is allowed by grammar but refused by all
		// properties and expanders.
		if len(tokens) == 0 {
			validationError("no value")
			continue
		}

		var (
			result expandedProperties
			err    error
		)
		if sh := pr.NewShortand(name); sh != 0 {
			result, err = expanders[sh](baseURL, sh, tokens)
		} else {
			// validate without any expansion
			var r namedProperty
			r, err = validateNonShorthand(baseURL, name, tokens, false)
			result = append(result, r)
		}

		if err != nil {
			validationError(err.Error())
			continue
		}

		important := declaration.Important

		for _, np := range result {
			ownDecls = append(ownDecls, Declaration{
				Name:      np.name,
				Value:     np.property,
				Important: important,
				Shortand:  np.shortand,
			})
		}
	}

	if len(out) == 0 || len(ownDecls) != 0 || len(rawDecls) != 0 {
		out = append(out, KeyedDeclarations{Selector: selectors, Declarations: ownDecls, Raw: rawDecls})
	}

	return out, nil
}

// If `token` is [Ident], return its lower name.
// Otherwise return empty string.
func getKeyword(token Token) string {
	if ident, ok := token.(pa.Ident); ok {
		return utils.AsciiLower(ident.Value)
	}
	return ""
}

func getKeywordT(token Token) pr.Keyword {
	if ident, ok := token.(pa.Ident); ok {
		// gopdfgo: flow-start i flow-end w układzie flex wyrównują jak flex-start i flex-end
		// (CSS Align 3 § 4.3); źródło ich nie znało. Innych właściwości z tymi słowami nie ma.
		switch keyword := utils.AsciiLower(ident.Value); keyword {
		case "flow-start":
			return pr.FlexStart
		case "flow-end":
			return pr.FlexEnd
		default:
			return pr.NewKeyword(keyword)
		}
	}
	return 0
}

// If `tokens` is a 1-element list of [Ident], return its name.
// Otherwise return empty string.
func getSingleKeyword(tokens []Token) string {
	if len(tokens) == 1 {
		return getKeyword(tokens[0])
	}
	return ""
}

// If `tokens` is a 1-element list of [Ident], return its name.
// Otherwise return 0.
func getSingleKeywordT(tokens []Token) pr.Keyword {
	if len(tokens) == 1 {
		return getKeywordT(tokens[0])
	}
	return 0
}

// negative  = true, percentage = false
func getLength(token Token, negative, percentage bool) pr.Dimension {
	switch token := token.(type) {
	case pa.Percentage:
		if percentage && (negative || token.ValueF >= 0) {
			return pr.PercToD(token.ValueF)
		}
	case pa.Dimension:
		unit, isKnown := LENGTHUNITS[string(token.Unit)]
		if isKnown && (negative || token.ValueF >= 0) {
			return pr.NewDim(pr.Float(token.ValueF), unit)
		}
	case pa.Number:
		if token.ValueF == 0 {
			return pr.NewDim(0, pr.Scalar)
		}
	case pa.FunctionBlock:
		// gopdfgo: calc(), min(), max(), clamp(). Wynik spoza zakresu nie unieważnia deklaracji, tylko
		// jest przycinany do zakresu (CSS Values 4 § 10.12); wyrażenie z procentem przycina układ
		// (layout.resolvePercentages).
		if node := parseCalcFunction(token); node != nil && (percentage || !node.HasPercentage()) {
			if !negative && !node.HasPercentage() {
				node = nonNegativeCalc(node)
			}
			return pr.Dimension{Unit: pr.Px, Calc: node}
		}
	}
	return pr.Dimension{}
}

// Return the value in radians of an <angle> token, or None.
func getAngle(token Token) (utils.Fl, bool) {
	if dim, ok := token.(pa.Dimension); ok {
		unit, in := AngleUnits[string(dim.Unit)]
		if in {
			return dim.ValueF * ANGLETORADIANS[unit], true
		}
	}
	return 0, false
}

// Return the value in dppx of a <resolution> token, or false.
func getResolution(token Token) (utils.Fl, bool) {
	if dim, ok := token.(pa.Dimension); ok {
		factor, in := RESOLUTIONTODPPX[string(dim.Unit)]
		if in {
			return dim.ValueF * factor, true
		}
	}
	return 0, false
}

// @validator()
// @commaSeparatedList
// @singleKeyword
// “background-attachment“ property validation.
func _backgroundAttachment(tokens []Token) string {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "scroll", "fixed", "local":
		return keyword
	default:
		return ""
	}
}

func backgroundAttachment(tokens []Token, _ string) pr.CssProperty {
	var out pr.Strings
	for _, part := range pa.SplitOnComma(tokens) {
		part = pa.RemoveWhitespace(part)
		result := _backgroundAttachment(part)
		if result == "" {
			return nil
		}
		out = append(out, result)
	}
	return out
}

// @validator("background-color")
// @validator("border-top-color")
// @validator("border-right-color")
// @validator("border-bottom-color")
// @validator("border-left-color")
// @validator("column-rule-color")
// @singleToken
func otherColors(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		c := pa.ParseColor(tokens[0])
		if !c.IsNone() {
			return pr.Color(c)
		}
	}
	return nil
}

// @validator()
// @singleToken
func outlineColor(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		token := tokens[0]
		if getKeyword(token) == "invert" {
			return pr.Color{Type: pa.ColorCurrentColor}
		} else if c := pa.ParseColor(token); !c.IsNone() {
			return pr.Color(c)
		}
	}
	return nil
}

// @validator()
// @singleKeyword
func borderCollapse(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "separate", "collapse":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “empty-cells“ property validation.
func emptyCells(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "show", "hide":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator("color")
// @singleToken
// “*-color“ && “color“ properties validation.
func color(tokens []Token, _ string) pr.DeclaredValue {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	result := pa.ParseColor(token)
	if result.IsNone() {
		// gopdfgo: błędna wartość unieważnia deklarację (CSS 2.1 § 4.2);
		// źródło przyjmowało ją jako kolor zerowy i tekst znikał
		return nil
	}
	// gopdfgo: barwa względna z currentColor (Deferred) nie jest równa inherit: liczy ją obliczanie
	// stylu z koloru rodzica (CSS Color 5 § 4.2)
	if result.Type == pa.ColorCurrentColor && result.Deferred == nil {
		return pr.Inherit
	} else {
		return pr.Color(result)
	}
}

// @validator("background-image", wantsBaseUrl=true)
// @commaSeparatedList
// @singleToken
func _backgroundImage(tokens []Token, baseUrl string) (pr.Image, error) {
	if len(tokens) != 1 {
		return nil, nil
	}
	token := tokens[0]

	if getKeyword(token) == "none" {
		return pr.NoneImage{}, nil
	}
	return getImage(token, baseUrl)
}

func backgroundImage(tokens []Token, baseUrl string) (pr.CssProperty, error) {
	var out pr.Images
	for _, part := range pa.SplitOnComma(tokens) {
		part = pa.RemoveWhitespace(part)
		result, err := _backgroundImage(part, baseUrl)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, nil
		}
		out = append(out, result)

	}
	return out, nil
}

var directionKeywords = map[[3]string]pr.DirectionType{
	// ("angle", radians)  0 upwards, then clockwise
	{"to", "top", ""}:    {Angle: 0},
	{"to", "right", ""}:  {Angle: pr.Fl(math.Pi) / 2},
	{"to", "bottom", ""}: {Angle: math.Pi},
	{"to", "left", ""}:   {Angle: math.Pi * 3 / 2},
	// ("corner", keyword)
	{"to", "top", "left"}:     {Corner: "top_left"},
	{"to", "left", "top"}:     {Corner: "top_left"},
	{"to", "top", "right"}:    {Corner: "top_right"},
	{"to", "right", "top"}:    {Corner: "top_right"},
	{"to", "bottom", "left"}:  {Corner: "bottom_left"},
	{"to", "left", "bottom"}:  {Corner: "bottom_left"},
	{"to", "bottom", "right"}: {Corner: "bottom_right"},
	{"to", "right", "bottom"}: {Corner: "bottom_right"},
}

// @validator("list-style-image", wantsBaseUrl=true)
// @singleToken
// “list-style-image“ property validation.
func listStyleImage(tokens []Token, baseUrl string) (pr.CssProperty, error) {
	if len(tokens) != 1 {
		return nil, nil
	}
	token := tokens[0]

	if getKeyword(token) == "none" {
		return pr.NoneImage{}, nil
	}
	// gopdfgo: wartością jest dowolny <image> (CSS Lists 3 § 3.1), także url("…") z adresem
	// w cudzysłowie, który tokenizer oddaje jako funkcję (CSS Syntax 3 § 4.3.6), i gradient. Źródło
	// odrzucało każdą funkcję, więc list-style-image: url("x.png") było ignorowane (testy WPT
	// list-style-image-005, list-style-image-gradients).
	image, err := getImage(token, baseUrl)
	if err != nil || image == nil {
		return nil, err
	}
	return image, nil
}

var centerKeywordFakeToken = pa.NewIdent("center", pa.Pos{})

// @validator(unstable=true)
func transformOrigin(tokens []Token, _ string) pr.CssProperty {
	// gopdfgo: trzecia wartość to przesunięcie z (<length>, CSS Transforms 1 § 7), potrzebne przy
	// funkcjach 3D; źródło ją pomijało bez sprawdzania
	z := pr.ZeroPixels
	if len(tokens) == 3 {
		z = getLength(tokens[2], true, false)
		if z.IsNone() {
			return nil
		}
		tokens = tokens[:2]
	}
	point := parse2dPosition(tokens)
	if point.IsNone() {
		return nil
	}
	return pr.TransformOrigin{Point: point, Z: z}
}

// @validator()
// @commaSeparatedList
// “background-position“ and “object-position“ property validation.
// See http://drafts.csswg.org/csswg/css-backgrounds-3/#the-background-position
func backgroundPosition(tokens []Token, _ string) pr.CssProperty {
	out := centers(tokens)

	if len(out) == 0 {
		return nil
	}

	return out
}

func centers(tokens []Token) pr.Centers {
	var out pr.Centers
	for _, part := range pa.SplitOnComma(tokens) {
		result := parsePosition(pa.RemoveWhitespace(part))
		if result.IsNone() {
			return nil
		}
		out = append(out, result)
	}
	return out
}

// object-position property validation
func objectPosition(tokens []Token, _ string) pr.CssProperty {
	out := centers(tokens)

	if len(out) == 0 {
		return nil
	}
	return out[0]
}

// Common syntax of background-position and transform-origin.
func parse2dPosition(tokens []Token) pr.Point {
	if len(tokens) == 1 {
		tokens = []Token{tokens[0], centerKeywordFakeToken}
	} else if len(tokens) != 2 {
		return pr.Point{}
	}

	token1, token2 := tokens[0], tokens[1]
	length1 := getLength(token1, true, true)
	length2 := getLength(token2, true, true)
	if !length1.IsNone() && !length2.IsNone() {
		return pr.Point{length1, length2}
	}
	keyword1, keyword2 := getKeyword(token1), getKeyword(token2)
	if !length1.IsNone() && (keyword2 == "top" || keyword2 == "center" || keyword2 == "bottom") {
		return pr.Point{length1, backgroundPositionsPercentages[keyword2]}
	} else if !length2.IsNone() && (keyword1 == "left" || keyword1 == "center" || keyword1 == "right") {
		return pr.Point{backgroundPositionsPercentages[keyword1], length2}
	} else if (keyword1 == "left" || keyword1 == "center" || keyword1 == "right") &&
		(keyword2 == "top" || keyword2 == "center" || keyword2 == "bottom") {
		return pr.Point{backgroundPositionsPercentages[keyword1], backgroundPositionsPercentages[keyword2]}
	} else if (keyword1 == "top" || keyword1 == "center" || keyword1 == "bottom") &&
		(keyword2 == "left" || keyword2 == "center" || keyword2 == "right") {
		// Swap tokens. They need to be in (horizontal, vertical) order.
		return pr.Point{backgroundPositionsPercentages[keyword2], backgroundPositionsPercentages[keyword1]}
	}
	return pr.Point{}
}

// @validator()
// @commaSeparatedList
// “background-repeat“ property validation.
func _backgroundRepeat(tokens []Token) [2]string {
	keywords := make([]string, len(tokens))
	for index, token := range tokens {
		keywords[index] = getKeyword(token)
	}

	switch len(keywords) {
	case 1:
		switch keywords[0] {
		case "repeat-x":
			return [2]string{"repeat", "no-repeat"}
		case "repeat-y":
			return [2]string{"no-repeat", "repeat"}
		case "no-repeat", "repeat", "space", "round":
			return [2]string{keywords[0], keywords[0]}
		}
	case 2:
		for _, k := range keywords {
			if !(k == "no-repeat" || k == "repeat" || k == "space" || k == "round") {
				return [2]string{}
			}
		}
		// OK
		return [2]string{keywords[0], keywords[1]}
	}
	return [2]string{}
}

func backgroundRepeat(tokens []Token, _ string) pr.CssProperty {
	var out pr.Repeats
	for _, part := range pa.SplitOnComma(tokens) {
		result := _backgroundRepeat(pa.RemoveWhitespace(part))
		if result == [2]string{} {
			return nil
		}
		out = append(out, result)
	}
	return out
}

// @validator()
// @commaSeparatedList
// Validation for “background-size“.
func _backgroundSize(tokens []Token) pr.Size {
	switch len(tokens) {
	case 1:
		token := tokens[0]
		keyword := getKeyword(token)
		switch keyword {
		case "contain":
			return pr.Size{Tag: pr.Contain}
		case "cover":
			return pr.Size{Tag: pr.Cover}
		case "auto":
			return pr.Size{Width: pr.TagToV(pr.Auto), Height: pr.TagToV(pr.Auto)}
		}
		length := getLength(token, false, true)
		if !length.IsNone() {
			return pr.Size{Width: length.Tagged(), Height: pr.TagToV(pr.Auto)}
		}
	case 2:
		var out pr.Size
		lengthW := getLength(tokens[0], false, true)
		lengthH := getLength(tokens[1], false, true)
		if !lengthW.IsNone() {
			out.Width = lengthW.Tagged()
		} else if getKeyword(tokens[0]) == "auto" {
			out.Width = pr.TagToV(pr.Auto)
		} else {
			return pr.Size{}
		}
		if !lengthH.IsNone() {
			out.Height = lengthH.Tagged()
		} else if getKeyword(tokens[1]) == "auto" {
			out.Height = pr.TagToV(pr.Auto)
		} else {
			return pr.Size{}
		}
		return out
	}
	return pr.Size{}
}

func backgroundSize(tokens []Token, _ string) pr.CssProperty {
	var out pr.Sizes
	for _, part := range pa.SplitOnComma(tokens) {
		result := _backgroundSize(pa.RemoveWhitespace(part))
		if (result == pr.Size{}) {
			return nil
		}
		out = append(out, result)
	}
	return out
}

// @validator("background-clip")
// @validator("background-origin")
// @commaSeparatedList
// @singleKeyword
// Validation for the “<box>“ type used in “background-clip“
//
//	and ``background-origin``.
func _box(tokens []Token) string {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "border-box", "padding-box", "content-box":
		return keyword
	default:
		return ""
	}
}

// gopdfgo: background-clip przyjmuje też wartość text (CSS Backgrounds 4 § 3.6): tło jest malowane
// tylko w kształcie tekstu elementu. Źródło znało tylko trzy pudełka.
func backgroundClip(tokens []Token, _ string) pr.CssProperty {
	var out pr.Strings
	for _, part := range pa.SplitOnComma(tokens) {
		part = pa.RemoveWhitespace(part)
		result := _box(part)
		if kw := getSingleKeyword(part); result == "" && (kw == "text" || kw == "border-area") {
			// gopdfgo: border-area – tło tylko tam, gdzie maluje obramowanie (CSS Backgrounds 4 § 3.6)
			result = kw
		}
		// gopdfgo: border-area || text – suma obu obszarów; inne połączenia nie są obsługiwane
		if len(part) == 2 && result == "" {
			a, b := getKeyword(part[0]), getKeyword(part[1])
			if (a == "border-area" && b == "text") || (a == "text" && b == "border-area") {
				result = "border-area text"
			}
		}
		if result == "" {
			return nil
		}
		out = append(out, result)
	}
	return out
}

func box(tokens []Token, _ string) pr.CssProperty {
	var out pr.Strings
	for _, part := range pa.SplitOnComma(tokens) {
		result := _box(pa.RemoveWhitespace(part))
		if result == "" {
			return nil
		}
		out = append(out, result)
	}
	return out
}

func borderDims(tokens []Token, negative, percentage bool) pr.CssProperty {
	lengths := make([]pr.Dimension, len(tokens))
	allLengths := true
	for index, token := range tokens {
		lengths[index] = getLength(token, negative, percentage)
		allLengths = allLengths && !lengths[index].IsNone()
	}
	if allLengths {
		if len(lengths) == 1 {
			return pr.Point{lengths[0], lengths[0]}
		} else if len(lengths) == 2 {
			return pr.Point{lengths[0], lengths[1]}
		}
	}
	return nil
}

// @validator()
// Validator for the `border-spacing` property.
func borderSpacing(tokens []Token, _ string) pr.CssProperty {
	return borderDims(tokens, true, false)
}

// @validator("border-top-right-radius")
// @validator("border-bottom-right-radius")
// @validator("border-bottom-left-radius")
// @validator("border-top-left-radius")
// Validator for the `border-*-radius` pr.
func borderCornerRadius(tokens []Token, _ string) pr.CssProperty {
	return borderDims(tokens, false, true)
}

// @validator("border-top-style")
// @validator("border-right-style")
// @validator("border-left-style")
// @validator("border-bottom-style")
// @validator("column-rule-style")
// @singleKeyword
// “border-*-style“ properties validation.
func borderStyle(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "none", "hidden", "dotted", "dashed", "double",
		"inset", "outset", "groove", "ridge", "solid":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator("break-before")
// @validator("break-after")
// @singleKeyword
// “break-before“ && “break-after“ properties validation.
func breakBeforeAfter(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "avoid", "avoid-page", "page", "left", "right",
		"recto", "verso", "avoid-column", "column", "always":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “break-inside“ property validation.
func breakInside(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "avoid", "avoid-page", "avoid-column":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “box-decoration-break“ property validation.
func boxDecorationBreak(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "slice", "clone":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “margin-break“ property validation.
func marginBreak(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "keep", "discard":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator(unstable=true)
// @singleToken
// “page“ property validation.
func page(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if ident, ok := token.(pa.Ident); ok {
		if utils.AsciiLower(ident.Value) == "auto" {
			return pr.Page("auto")
		}
		return pr.Page(ident.Value)
	}
	return nil
}

// @validator("bleed-left")
// @validator("bleed-right")
// @validator("bleed-top")
// @validator("bleed-bottom")
// @singleToken
// “bleed“ property validation.
func bleed(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	if keyword == "auto" {
		return pr.TaggedDim{Tag: pr.Auto}
	} else {
		return getLength(token, true, false).Tagged()
	}
}

// @validator()
// “marks“ property validation.
func marks(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 2 {
		keywords := [2]string{getKeyword(tokens[0]), getKeyword(tokens[1])}
		if keywords == [2]string{"crop", "cross"} || keywords == [2]string{"cross", "crop"} {
			return pr.Marks{Crop: true, Cross: true}
		}
	} else if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		switch keyword {
		case "crop":
			return pr.Marks{Crop: true}
		case "cross":
			return pr.Marks{Cross: true}
		case "none":
			return pr.Marks{}
		}
	}
	return nil
}

// @validator("outline-style")
// @singleKeyword
// “outline-style“ properties validation.
func outlineStyle(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "none", "dotted", "dashed", "double", "inset",
		"outset", "groove", "ridge", "solid":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator("border-top-width")
// @validator("border-right-width")
// @validator("border-left-width")
// @validator("border-bottom-width")
// @validator("column-rule-width")
// @validator("outline-width")
// @singleToken
// Border, column rule && outline widths properties validation.
func borderWidth(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, false, false)
	if !length.IsNone() {
		return length.Tagged()
	}
	tag := getKeywordT(token)
	if tag == pr.Thin || tag == pr.Medium || tag == pr.Thick {
		return pr.TaggedDim{Tag: tag}
	}
	return nil
}

// @single_token
func borderImageSource(tokens []Token, baseURL string) (pr.CssProperty, error) {
	if len(tokens) != 1 {
		return nil, nil
	}
	token := tokens[0]
	if getKeyword(token) == "none" {
		return pr.NoneImage{}, nil
	}
	return getImage(token, baseURL)
}

func borderImageSlice(tokens []Token, _ string) pr.CssProperty {
	var (
		values pr.Values
		fill   bool
	)
	for i, token := range tokens {
		// Don't use get_length() because a dimension with a unit is disallowed.
		if v, ok := token.(pa.Percentage); ok && v.ValueF >= 0 {
			values = append(values, pr.PercToV(v.ValueF))
		} else if v, ok := token.(pa.Number); ok && v.ValueF >= 0 {
			values = append(values, pr.FToV(v.ValueF))
		} else if getKeyword(token) == "fill" && !fill && (i == 0 || i == len(tokens)-1) {
			fill = true
			values = append(values, pr.TagToV(pr.Fill))
		} else {
			return nil
		}
	}
	// gopdfgo: samo „fill” bez liczby jest niepoprawne (CSS Backgrounds 3 § 6.2)
	if L := len(values); (fill && 2 <= L && L <= 5) || (!fill && 1 <= L && L <= 4) {
		return values
	}
	return nil
}

func borderImageWidth(tokens []Token, _ string) pr.CssProperty {
	var values pr.Values
	for _, token := range tokens {
		if getKeyword(token) == "auto" {
			values = append(values, pr.TagToV(pr.Auto))
		} else if v, ok := token.(pa.Number); ok && v.ValueF >= 0 {
			values = append(values, pr.FToV(v.ValueF))
		} else {
			if length := getLength(token, false, true); !length.IsNone() {
				values = append(values, length.Tagged())
			} else {
				return nil
			}
		}
	}

	if L := len(values); 1 <= L && L <= 4 {
		return values
	}
	return nil
}

func borderImageOutset(tokens []Token, _ string) pr.CssProperty {
	var values pr.Values
	for _, token := range tokens {
		if v, ok := token.(pa.Number); ok && v.ValueF >= 0 {
			values = append(values, pr.FToV(v.ValueF))
		} else {
			if length := getLength(token, false, false); !length.IsNone() {
				values = append(values, length.Tagged())
			} else {
				return nil
			}
		}
	}
	if L := len(values); 1 <= L && L <= 4 {
		return values
	}
	return nil
}

func borderImageRepeat(tokens []Token, _ string) pr.CssProperty {
	if L := len(tokens); 1 <= L && L <= 2 {
		var keywords pr.Strings
		for _, token := range tokens {
			switch k := getKeyword(token); k {
			case "stretch", "repeat", "round", "space":
				keywords = append(keywords, k)
			default:
				return nil
			}
		}
		return keywords
	}
	return nil
}

// @property()
// @single_keyword
func maskBorderMode(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "luminance", "alpha":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
// “column-width“ property validation.
func columnWidth(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, false, false)
	if !length.IsNone() {
		return length.Tagged()
	}
	keyword := getKeyword(token)
	if keyword == "auto" {
		return pr.TagToV(pr.Auto)
	}
	return nil
}

// @validator()
// @singleKeyword
// “column-span“ property validation.
func columnSpan(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "all", "none":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// Validation for the “box-sizing“ property from css3-ui
func boxSizing(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "padding-box", "border-box", "content-box":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “caption-side“ properties validation.
func captionSide(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "top", "bottom":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “clear“ property validation.
func clear(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "left", "right", "both", "none":
		return pr.String(keyword)
	case "inline-start": // gopdfgo: wartości logiczne przy piśmie poziomym od lewej (jak w logical.go)
		return pr.String("left")
	case "inline-end":
		return pr.String("right")
	default:
		return nil
	}
}

// @validator()
// @singleToken
// Validation for the “clip“ property.
func clip(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	name, args := pa.ParseFunction(token)
	if name != "" {
		if name == "rect" && len(args) == 4 {
			var values pr.Values
			for _, arg := range args {
				if getKeyword(arg) == "auto" {
					values = append(values, pr.TagToV(pr.Auto))
				} else {
					length := getLength(arg, true, false)
					if !length.IsNone() {
						values = append(values, length.Tagged())
					}
				}
			}
			if len(values) == 4 {
				return values
			}
		}
	}
	if getKeyword(token) == "auto" {
		return pr.Values{}
	}
	return nil
}

// @validator(wantsBaseUrl=true)
// “content“ property validation.
func content(tokens []Token, baseUrl string) (pr.CssProperty, error) {
	var token Token
	for len(tokens) > 0 {
		if len(tokens) >= 2 {
			if lit, ok := tokens[1].(pa.Literal); ok && lit.Value == "," {
				token, tokens = tokens[0], tokens[2:]
				im, err := getImage(token, baseUrl)
				if err != nil {
					return nil, err
				}
				if im == nil {
					ur, atr, err := getUrl(token, baseUrl)
					if err != nil || (ur.IsNone() && atr.IsNone()) {
						return nil, err
					}
				}
			} else {
				break
			}
		} else {
			break
		}
	}

	if len(tokens) == 0 {
		return nil, nil
	}
	if len(tokens) >= 3 {
		lit, ok := tokens[len(tokens)-2].(pa.Literal)
		if tokens[len(tokens)-1].Kind() == pa.KString && ok && lit.Value == "/" {
			// Ignore text for speech
			tokens = tokens[:len(tokens)-2]
		}
	}

	keyword := getSingleKeyword(tokens)
	if keyword == "normal" || keyword == "none" {
		return pr.SContent{String: keyword}, nil
	}
	l, err := getContentList(tokens, baseUrl)
	if l == nil || err != nil {
		return nil, err
	}
	return pr.SContent{Contents: l}, nil
}

// @validator()
// “counter-increment“ property validation.
func counterIncrement(tokens []Token, _ string) (pr.CssProperty, error) {
	ci, err := counter(tokens, 1)
	if err != nil || ci == nil {
		return nil, err
	}
	return pr.SIntStrings{Values: ci}, nil
}

// “counter-reset“ property validation.
// “counter-set“ property validation.
func counterReset(tokens []Token, _ string) (pr.CssProperty, error) {
	if ci, ok := reversedCounters(tokens); ok {
		return pr.SIntStrings{Values: ci}, nil
	}
	ci, err := counter(tokens, 0)
	if err != nil || ci == nil {
		return nil, err
	}
	return pr.SIntStrings{Values: ci}, err
}

// reversedCounters (gopdfgo) czyta counter-reset zawierające reversed(nazwa)
// (CSS Lists 3 § 4.1): „[ <nazwa> <liczba>? | reversed(<nazwa>) <liczba>? ]+”.
// Drugi wynik jest fałszywy, gdy lista nie ma takiego zapisu albo jest błędna;
// wtedy decyduje zwykła walidacja. Źródło odrzucało całą deklarację.
func reversedCounters(tokens []Token) ([]pr.IntString, bool) {
	var results []pr.IntString
	found := false
	for i := 0; i < len(tokens); i++ {
		var entry pr.IntString
		switch token := tokens[i].(type) {
		case pa.Ident:
			if token.Value == "none" || token.Value == "initial" || token.Value == "inherit" {
				return nil, false
			}
			entry.String = token.Value
		case pa.FunctionBlock:
			args := pa.RemoveWhitespace(token.Arguments)
			if utils.AsciiLower(token.Name) != "reversed" || len(args) != 1 {
				return nil, false
			}
			name, ok := args[0].(pa.Ident)
			if !ok {
				return nil, false
			}
			entry = pr.IntString{String: name.Value, Reversed: true, AutoStart: true}
			found = true
		default:
			return nil, false
		}
		if i+1 < len(tokens) {
			if number, ok := tokens[i+1].(pa.Number); ok && number.IsInt() {
				entry.Int, entry.AutoStart = number.Int(), false
				i++
			}
		}
		results = append(results, entry)
	}
	return results, found
}

// isReservedCounterName: nazwa licznika to <custom-ident> bez słów kluczowych wspólnych dla całego CSS,
// "default" i "none" (CSS Lists 3 § 4, CSS Values 4 § 4.2).
// gopdfgo: źródło odrzucało tylko none, initial i inherit, z rozróżnianiem wielkości liter,
// a w funkcjach counter() i counters() nie sprawdzało nazwy wcale.
func isReservedCounterName(name string) bool {
	switch utils.AsciiLower(name) {
	case "none", "initial", "inherit", "unset", "revert", "revert-layer", "default":
		return true
	}
	return false
}

// “counter-increment“ && “counter-reset“ properties validation.
func counter(tokens []Token, defaultInteger int) ([]pr.IntString, error) {
	if getSingleKeyword(tokens) == "none" {
		return []pr.IntString{}, nil
	}
	if len(tokens) == 0 {
		return nil, errors.New("got an empty token list")
	}
	var (
		results []pr.IntString
		integer int
	)
	iter := pa.NewIter(tokens)
	token := iter.Next()
	for token != nil {
		ident, ok := token.(pa.Ident)
		if !ok {
			return nil, nil // expected a keyword here
		}
		counterName := ident.Value
		if isReservedCounterName(string(counterName)) {
			return nil, fmt.Errorf("invalid counter name: %s", counterName)
		}
		token = iter.Next()
		if number, ok := token.(pa.Number); ok && number.IsInt() { // implies token != nil
			// Found an integer. Use it and get the next token
			integer = number.Int()
			token = iter.Next()
		} else {
			// Not an integer. Might be the next counter name.
			// Keep `token` for the next loop iteration.
			integer = defaultInteger
		}
		results = append(results, pr.IntString{String: string(counterName), Int: integer})
	}
	return results, nil
}

// @validator("top")
// @validator("right")
// @validator("left")
// @validator("bottom")
// @validator("margin-top")
// @validator("margin-right")
// @validator("margin-bottom")
// @validator("margin-left")
// @singleToken
// “margin-*“ properties validation.
func lengthOrAuto(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, true, true)
	if !length.IsNone() {
		return pr.TaggedDim{Dimension: length}
	}
	if getKeyword(token) == "auto" {
		return pr.TaggedDim{Tag: pr.Auto}
	}
	return nil
}

// @validator("height")
// @validator("width")
// @singleToken
// Validation for the “width“ && “height“ pr.
func widthHeight(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, false, true)
	if !length.IsNone() {
		return length.Tagged()
	}
	if getKeyword(token) == "auto" {
		return pr.TagToV(pr.Auto)
	}
	// gopdfgo: min-content, max-content, fit-content (CSS Sizing 3 § 2.1)
	if intrinsic := pr.IntrinsicSizeFromKeyword(getKeyword(token)); intrinsic != pr.IntrinsicNone {
		return pr.TaggedDim{Tag: pr.Auto, Intrinsic: intrinsic}
	}
	return nil
}

// Validation for the “column-gap“ and "row-gap" property.
func gap(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	// gopdfgo: odstęp może być procentem (CSS Box Alignment 3 § 8.1);
	// źródło odrzucało taką deklarację
	length := getLength(token, false, true)
	if !length.IsNone() {
		return length.Tagged()
	}
	if getKeyword(token) == "normal" {
		return pr.TagToV(pr.Normal)
	}
	return nil
}

// @validator()
// @singleKeyword
// “column-fill“ property validation.
func columnFill(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "balance":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “direction“ property validation.
func direction(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	keyword := getKeywordT(tokens[0])
	switch keyword {
	case pr.Ltr, pr.Rtl:
		return pr.Keyword(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “display“ property validation.
func display(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeywordT(tokens)
	switch keyword {
	case pr.None, pr.TableCaption, pr.TableRowGroup, pr.TableCell,
		pr.TableHeaderGroup, pr.TableFooterGroup, pr.TableRow,
		pr.TableColumnGroup, pr.TableColumn:
		return pr.Display{Outside: keyword}
	case pr.InlineTable:
		return pr.Display{Outside: pr.Inline, Inside: pr.Table}
	case pr.InlineFlex:
		return pr.Display{Outside: pr.Inline, Inside: pr.Flex}
	case pr.InlineGrid:
		return pr.Display{Outside: pr.Inline, Inside: pr.Grid}
	case pr.InlineBlock:
		return pr.Display{Outside: pr.Inline, Inside: pr.FlowRoot}
	}
	// gopdfgo: starsze display: -webkit-box i -webkit-inline-box (CSS Overflow 4 § 4.3); wartość
	// obliczona zależy od -webkit-box-orient (tree.display). Źródło odrzucało te wartości.
	if len(tokens) == 1 {
		switch getKeyword(tokens[0]) {
		case "-webkit-box":
			return pr.Display{Outside: pr.Block, Inside: pr.Flex, WebkitBox: true}
		case "-webkit-inline-box":
			return pr.Display{Outside: pr.Inline, Inside: pr.Flex, WebkitBox: true}
		}
	}
	// gopdfgo: display: contents; źródło odrzucało tę wartość jako nieznaną
	if len(tokens) == 1 && getKeyword(tokens[0]) == "contents" {
		return pr.Display{Outside: pr.Inline, Inside: pr.Flow, Contents: true}
	}

	var outside, inside, listItem pr.Keyword
	for _, token := range tokens {
		value := getKeywordT(token)
		switch value {
		case pr.Block, pr.Inline:
			if outside != 0 {
				return nil
			}
			outside = value
		case pr.Flow, pr.FlowRoot, pr.Table, pr.Flex, pr.Grid:
			if inside != 0 {
				return nil
			}
			inside = value
		case pr.ListItem:
			if listItem != 0 {
				return nil
			}
			listItem = value
		default:
			return nil
		}
	}

	if outside == 0 {
		outside = pr.Block
	}
	if inside == 0 {
		inside = pr.Flow
	}

	if listItem == 0 || (inside == pr.Flow || inside == pr.FlowRoot) {
		return pr.Display{Outside: outside, Inside: inside, ListItem: listItem}
	}

	return nil
}

// @validator("float")
// @singleKeyword
// “float“ property validation.
func float(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "left", "right", "footnote", "none":
		return pr.String(keyword)
	case "inline-start": // gopdfgo: wartości logiczne przy piśmie poziomym od lewej
		return pr.String("left")
	case "inline-end":
		return pr.String("right")
	default:
		return nil
	}
}

// genericFamilies (gopdfgo) to słowa kluczowe rodzin generycznych (CSS Fonts 4 § 2.1.3).
var genericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "cursive": true, "fantasy": true, "monospace": true,
	"system-ui": true, "emoji": true, "math": true, "fangsong": true,
	"ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true,
}

// QuotedFamilyName (gopdfgo) zwraca nazwę rodziny podaną w cudzysłowie. Nazwa równa słowu kluczowemu
// rodziny generycznej jest wtedy zwykłą nazwą fontu, nie rodziną generyczną (CSS Fonts 4 § 2.1.2),
// więc dostaje cudzysłowy, z którymi ani tablica rodzin generycznych, ani podstawienia go-text jej nie
// rozpoznają. Tak samo jest zapisywana w deskryptorze font-family reguły @font-face. Źródło gubiło
// różnicę między "serif" a serif.
func QuotedFamilyName(name string) string {
	if genericFamilies[strings.ToLower(name)] {
		return `"` + name + `"`
	}
	return name
}

func _fontFamily(tokens []Token) string {
	if len(tokens) == 0 {
		return ""
	}
	if tt, ok := tokens[0].(pa.String); len(tokens) == 1 && ok {
		return QuotedFamilyName(tt.Value)
	} else if len(tokens) > 0 {
		var values []string
		for _, token := range tokens {
			if tt, ok := token.(pa.Ident); ok {
				values = append(values, string(tt.Value))
			} else {
				return ""
			}
		}
		return strings.Join(values, " ")
	}
	return ""
}

// @validator()
// @commaSeparatedList
// “font-family“ property validation.
func fontFamily(tokens []Token, _ string) pr.CssProperty {
	var out pr.Strings
	for _, part := range pa.SplitOnComma(tokens) {
		result := _fontFamily(pa.RemoveWhitespace(part))
		if result == "" {
			return nil
		}
		out = append(out, result)
	}
	return out
}

// @validator()
// @singleKeyword
func fontKerning(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "normal", "none":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
func fontLanguageOverride(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	if keyword == "normal" {
		return pr.String(keyword)
	}
	if tt, ok := token.(pa.String); ok {
		return pr.String(tt.Value)
	}
	return nil
}

func parseFontVariant(tokens []Token, all utils.Set, couples [][]string) pr.SStrings {
	var values []string
	isInValues := func(s string, vs []string) bool {
		for _, v := range vs {
			if s == v {
				return true
			}
		}
		return false
	}
	for _, token := range tokens {
		ident, isIdent := token.(pa.Ident)
		if !isIdent {
			return pr.SStrings{}
		}
		identValue := string(ident.Value)
		if all.Has(identValue) {
			var concurrentValues []string
			for _, couple := range couples {
				if isInValues(identValue, couple) {
					concurrentValues = couple
					break
				}
			}
			for _, value := range concurrentValues {
				if isInValues(value, values) {
					return pr.SStrings{}
				}
			}
			values = append(values, identValue)
		} else {
			return pr.SStrings{}
		}
	}
	if len(values) > 0 {
		return pr.SStrings{Strings: values}
	}
	return pr.SStrings{}
}

// @validator()
func fontVariantLigatures(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		if keyword == "normal" || keyword == "none" {
			return pr.SStrings{String: keyword}
		}
	}
	ss := parseFontVariant(tokens, allLigaturesValues, couplesLigatures)
	if ss.IsNone() {
		return nil
	}
	return ss
}

// @validator()
// @singleKeyword
func fontVariantPosition(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "normal", "sub", "super":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
func fontVariantCaps(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "normal", "small-caps", "all-small-caps", "petite-caps",
		"all-petite-caps", "unicase", "titling-caps":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
func fontVariantNumeric(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		if keyword == "normal" {
			return pr.SStrings{String: keyword}
		}
	}
	ss := parseFontVariant(tokens, allNumericValues, couplesNumeric)
	if ss.IsNone() {
		return nil
	}
	return ss
}

// @validator()
// “font-feature-settings“ property validation.
func fontFeatureSettings(tokens []Token, _ string) pr.CssProperty {
	s, ok := _fontFeatureSettings(tokens)
	if !ok {
		return nil
	}
	return s
}

func _fontFeatureSettings(tokens []Token) (pr.FontFeatures, bool) {
	if len(tokens) == 1 && getKeyword(tokens[0]) == "normal" {
		return nil, true
	}

	fontFeatureSettingsList := func(tokens []Token) pr.FontFeature {
		var token Token
		feature, value := [4]byte{}, uint32(0)

		if len(tokens) == 2 {
			tokens, token = tokens[0:1], tokens[1]
			switch tt := token.(type) {
			case pa.Ident:
				// gopdfgo: tylko on, off albo liczba całkowita >= 0 (CSS Fonts 4 § 6.12); inna
				// wartość unieważnia deklarację, a źródło brało ją za 0
				switch utils.AsciiLower(tt.Value) {
				case "on":
					value = 1
				case "off":
					value = 0
				default:
					return pr.FontFeature{}
				}
			case pa.Number:
				if !tt.IsInt() || tt.Int() < 0 {
					return pr.FontFeature{}
				}
				value = uint32(tt.Int())
			default:
				return pr.FontFeature{}
			}
		} else if len(tokens) == 1 {
			value = 1
		}

		if len(tokens) == 1 {
			token = tokens[0]
			if tt, ok := token.(pa.String); ok && len(tt.Value) == 4 {
				for _, letter := range tt.Value {
					if !(0x20 <= letter && letter <= 0x7f) {
						return pr.FontFeature{}
					}
				}
				copy(feature[:], tt.Value)
			}
		}

		return pr.FontFeature{Tag: feature, Value: value}
	}

	var out pr.FontFeatures
	for _, part := range pa.SplitOnComma(tokens) {
		result := fontFeatureSettingsList(pa.RemoveWhitespace(part))
		if result.Tag == ([4]byte{}) { // invalid tag
			return nil, false
		}
		out = append(out, result)
	}
	return out, len(out) != 0
}

// @validator()
// @singleKeyword
func fontVariantAlternates(tokens []Token, _ string) pr.CssProperty {
	// gopdfgo: źródło przyjmowało tylko „normal” i „historical-forms”; funkcje
	// stylistic(), styleset(), character-variant(), swash(), ornaments()
	// i annotation() według CSS Fonts 4 § 6.8, zob. fontVariantAlternatesValue
	if getSingleKeyword(tokens) == "normal" {
		return pr.String("normal")
	}
	return fontVariantAlternatesValue(tokens)
}

// @validator()
func fontVariantEastAsian(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		if keyword == "normal" {
			return pr.SStrings{String: keyword}
		}
	}
	ss := parseFontVariant(tokens, allEastAsianValues, couplesEastAsian)
	if ss.IsNone() {
		return nil
	}
	return ss
}

// @property()
// “font-variation-settings“ property validation.
func fontVariationSettings(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 && getKeyword(tokens[0]) == "normal" {
		return pr.SFloatStrings{String: "normal"}
	}
	// @comma_separated_list
	fontVariationSettingsList := func(tokens []Token) (pr.FloatString, bool) {
		if len(tokens) == 2 {
			keyV, ok1 := tokens[0].(pa.String)
			valueV, ok2 := tokens[1].(pa.Number)
			if ok1 && ok2 {
				return pr.FloatString{String: keyV.Value, Float: valueV.ValueF}, true
			}
		}
		return pr.FloatString{}, false
	}

	var out pr.SFloatStrings
	for _, part := range pa.SplitOnComma(tokens) {
		result, ok := fontVariationSettingsList(pa.RemoveWhitespace(part))
		if !ok {
			return nil
		}
		out.Values = append(out.Values, result)
	}
	return out
}

// @validator()
// @singleToken
// “font-size“ property validation.
func fontSize(tokens []Token, _ string) (pr.CssProperty, error) {
	if len(tokens) != 1 {
		return nil, nil
	}
	token := tokens[0]
	length := getLength(token, false, true)
	if !length.IsNone() {
		return length.Tagged(), nil
	}
	tag := getKeywordT(token)
	if isIn := pr.XxSmall <= tag && tag <= pr.XxxLarge; isIn || tag == pr.Smaller || tag == pr.Larger {
		return pr.TaggedDim{Tag: tag}, nil
	}
	return nil, nil
}

// @validator()
// @singleKeyword
// “font-style“ property validation.
func fontStyle(tokens []Token, _ string) pr.CssProperty {
	// gopdfgo: oblique z kątem od -90deg do 90deg (CSS Fonts 4 § 3.3); wartość zapisana jako
	// "oblique <stopnie>", zob. text.newFontStyle. Źródło przyjmowało tylko słowa kluczowe.
	if len(tokens) == 2 && getKeyword(tokens[0]) == "oblique" {
		radians, ok := getAngle(tokens[1])
		degrees := radians * 180 / math.Pi
		if !ok || degrees < -90-1e-6 || degrees > 90+1e-6 {
			return nil
		}
		return pr.String(fmt.Sprintf("oblique %g", math.Round(float64(degrees)*1000)/1000))
	}
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "normal", "italic", "oblique":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// Validation for the “font-stretch“ property.
func fontStretch(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "ultra-condensed", "extra-condensed", "condensed", "semi-condensed",
		"normal", "semi-expanded", "expanded", "extra-expanded", "ultra-expanded":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “font-size-adjust“ (CSS Fonts 5 § 2.7):
// none | [ ex-height | cap-height | ch-width | ic-width | ic-height ]? [ from-font | <number [0,∞]> ].
// Wynik to pr.SBoolFloat: String = metryka (pusty dla none; sama liczba oznacza ex-height),
// Bool = from-font, Float = podana liczba. Źródło właściwości nie znało.
func fontSizeAdjust(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 0 || len(tokens) > 2 {
		return nil
	}
	out := pr.SBoolFloat{String: "ex-height"}
	hasMetric := len(tokens) == 2
	if hasMetric {
		switch metric := getKeyword(tokens[0]); metric {
		case "ex-height", "cap-height", "ch-width", "ic-width", "ic-height":
			out.String = metric
		default:
			return nil
		}
		tokens = tokens[1:]
	}
	switch token := tokens[0].(type) {
	case pa.Number:
		if token.ValueF < 0 {
			return nil
		}
		out.Float = pr.Fl(token.ValueF)
		return out
	case pa.FunctionBlock:
		// calc() o wyniku liczbowym; wynik ujemny przycinany do zera (CSS Values 4 § 10.12)
		node := parseCalcFunction(token)
		if node == nil {
			return nil
		}
		result, err := node.Resolve(func(v pr.Float, _ pr.Unit) pr.Float { return v })
		if err != nil || !result.IsNumber {
			return nil
		}
		// gopdfgo: NaN najwyższego poziomu działa jak 0 (CSS Values 4 § 10.9)
		out.Float = pr.Fl(max(0, result.Pixels.NaNToZero()))
		return out
	default:
		switch getKeyword(token) {
		case "from-font":
			out.Bool = true
			return out
		case "none":
			if !hasMetric {
				return pr.SBoolFloat{}
			}
		}
		return nil
	}
}

// @validator()
// @singleToken
// “font-weight“ property validation.
func fontWeight(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	if keyword == "normal" || keyword == "bold" || keyword == "bolder" || keyword == "lighter" {
		return pr.IntString{String: keyword}
	}
	// gopdfgo: <number [1,1000]> (CSS Fonts 4 § 2.2); źródło przyjmowało tylko wielokrotności 100.
	// Grubość ułamkowa jest zaokrąglana, bo wartość obliczona jest u nas liczbą całkowitą.
	if number, ok := token.(pa.Number); ok && number.ValueF >= 1 && number.ValueF <= 1000 {
		return pr.IntString{Int: int(math.Round(float64(number.ValueF)))}
	}
	return nil
}

// @validator()
// @single_keyword
func objectFit(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	// TODO: Figure out what the spec means by "'scale-down' flag".
	//  As of this writing, neither Firefox nor chrome support
	//  anything other than a single keyword as is done here.
	switch keyword {
	case "fill", "contain", "cover", "none", "scale-down":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator(unstable=true)
// @singleToken
func imageResolution(tokens []Token, _ string) pr.CssProperty {
	// TODO: support "snap" && "from-image"
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	value, ok := getResolution(token)
	if !ok {
		return nil
	}
	return pr.FToV(pr.Fl(value))
}

// @validator("letter-spacing")
// @validator("word-spacing")
// @singleToken
// Validation for “letter-spacing“ && “word-spacing“.
func spacing(tokens []Token, _ string) pr.CssProperty {
	return spacingValue(tokens, false)
}

// gopdfgo: word-spacing przyjmuje też procent, liczony od szerokości znaku U+0020 w foncie elementu
// (CSS Text 4 § 10.1). Źródło przyjmowało samą długość.
func wordSpacing(tokens []Token, _ string) pr.CssProperty {
	return spacingValue(tokens, true)
}

func spacingValue(tokens []Token, percentage bool) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if getKeyword(token) == "normal" {
		return pr.TaggedDim{Tag: pr.Normal}
	}
	length := getLength(token, true, percentage)
	if !length.IsNone() {
		return length.Tagged()
	}
	return nil
}

// @validator()
// @singleToken
// “line-height“ property validation.
func lineHeight(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if getKeyword(token) == "normal" {
		return pr.TagToV(pr.Normal)
	}

	switch tt := token.(type) {
	case pa.Number:
		if tt.ValueF >= 0 {
			return pr.NewDim(pr.Float(tt.ValueF), pr.Scalar).Tagged()
		}
	case pa.Percentage:
		if tt.ValueF >= 0 {
			return pr.PercToV(tt.ValueF)
		}
	case pa.Dimension:
		if tt.ValueF >= 0 {
			l := getLength(token, true, false)
			if l.IsNone() {
				return nil
			}
			return l.Tagged()
		}
	case pa.FunctionBlock:
		// gopdfgo: calc() dające długość; wariant liczbowy i procentowy nie jest obsługiwany
		if l := getLength(token, true, false); !l.IsNone() {
			return l.Tagged()
		}
	}
	return nil
}

// @validator()
// @singleKeyword
// “list-style-position“ property validation.
func listStylePosition(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "inside", "outside":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
// “list-style-type“ property validation.
func listStyleType(tokens []Token, _ string) pr.CssProperty {
	out, ok := listStyleType_(tokens)
	if ok {
		return out
	}
	return nil
}

func listStyleType_(tokens []Token) (out pr.CounterStyleID, ok bool) {
	if len(tokens) != 1 {
		return out, false
	}
	token := tokens[0]
	switch token := token.(type) {
	case pa.Ident:
		return pr.CounterStyleID{Name: string(token.Value)}, true
	case pa.String:
		return pr.CounterStyleID{Type: "string", Name: token.Value}, true
	case pa.FunctionBlock:
		if token.Name != "symbols" {
			return out, false
		}
		functionArguments := pa.RemoveWhitespace(token.Arguments)
		if len(functionArguments) == 0 {
			return out, false
		}
		arguments := []string{"symbolic"}
		if arg0, ok := functionArguments[0].(pa.Ident); ok {
			if arg0.Value == "cyclic" || arg0.Value == "numeric" || arg0.Value == "alphabetic" || arg0.Value == "symbolic" || arg0.Value == "fixed" {
				arguments = []string{string(arg0.Value)}
				functionArguments = functionArguments[1:]
			} else {
				return out, false
			}
		}

		if len(functionArguments) == 0 {
			return out, false
		}

		for _, arg := range functionArguments {
			if str, ok := arg.(pa.String); ok {
				arguments = append(arguments, str.Value)
			} else {
				return out, false
			}
		}

		if arguments[0] == "alphabetic" || arguments[0] == "numeric" {
			if len(arguments) < 3 {
				return out, false
			}
		}
		return pr.CounterStyleID{Type: "symbols()", Name: arguments[0], Symbols: arguments[1:]}, true
	default:
		return out, false
	}
}

// @validator("min-width")
// @validator("min-height")
// @singleToken
// “min-width“ && “min-height“ properties validation.
func minWidthHeight(tokens []Token, _ string) pr.CssProperty {
	// See https://www.w3.org/TR/css-flexbox-1/#min-size-auto
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	if keyword == "auto" {
		return pr.TaggedDim{Tag: pr.Auto}
	}
	if intrinsic := pr.IntrinsicSizeFromKeyword(keyword); intrinsic != pr.IntrinsicNone {
		return pr.TaggedDim{Tag: pr.Auto, Intrinsic: intrinsic}
	}

	dim, ok := dimension(tokens)
	if ok {
		return pr.TaggedDim{Dimension: dim}
	}

	return nil
}

// @validator("padding-top")
// @validator("padding-right")
// @validator("padding-bottom")
// @validator("padding-left")
// @singleToken
// “padding-*“ properties validation.
func lengthOrPercentage(tokens []Token, _ string) pr.CssProperty {
	dim, ok := dimension(tokens)
	if ok {
		return dim.Tagged()
	}
	return nil
}

func dimension(tokens []Token) (pr.Dimension, bool) {
	if len(tokens) != 1 {
		return pr.Dimension{}, false
	}
	token := tokens[0]
	l := getLength(token, false, true)
	if l.IsNone() {
		return pr.Dimension{}, false
	}
	return l, true
}

// @validator("max-width")
// @validator("max-height")
// @singleToken
// Validation for max-width && max-height
func maxWidthHeight(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, false, true)
	if !length.IsNone() {
		return length.Tagged()
	}
	if getKeyword(token) == "none" {
		return pr.NewDim(pr.Inf, pr.Px).Tagged()
	}
	if intrinsic := pr.IntrinsicSizeFromKeyword(getKeyword(token)); intrinsic != pr.IntrinsicNone {
		out := pr.NewDim(pr.Inf, pr.Px).Tagged()
		out.Intrinsic = intrinsic
		return out
	}
	return nil
}

// @validator()
// @singleToken
// Validation for the “opacity“ property.
func opacity(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok {
		return pr.Float(min(1, max(0, number.ValueF)))
	} else if perc, ok := token.(pa.Percentage); ok {
		return pr.Float(min(1, max(0, perc.ValueF/100)))
	}

	return nil
}

// @validator()
// @singleToken
// Validation for the “z-index“ property.
func zIndex(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if getKeyword(token) == "auto" {
		return pr.IntString{String: "auto"}
	}
	if number, ok := token.(pa.Number); ok {
		if number.IsInt() {
			return pr.IntString{Int: number.Int()}
		}
	}
	return nil
}

// @validator("orphans")
// @validator("widows")
// @singleToken
// Validation for the “orphans“ && “widows“ pr.
func orphansWidows(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok {
		value := number.Int()
		if number.IsInt() && value >= 1 {
			return pr.Int(value)
		}
	}
	return nil
}

// @validator()
// @singleToken
// Validation for the “column-count“ property.
func columnCount(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok {
		value := number.Int()
		if number.IsInt() && value >= 1 {
			return pr.IntString{Int: value}
		}
	}
	if getKeyword(token) == "auto" {
		return pr.IntString{String: "auto"}
	}
	return nil
}

// @validator()
// @singleKeyword
// Validation for the “overflow“ property.
func overflow(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "visible", "hidden", "scroll":
		return pr.String(keyword)
	case "clip":
		// gopdfgo: overflow: clip (CSS Overflow 3) przycina jak hidden, ale nie tworzy kontenera przewijania
		// ani nowego kontekstu formatowania; w źródle wartość była odrzucana i treść nie była przycinana.
		return pr.String("clip")
	default:
		return nil
	}
}

// gopdfgo: “line-break“ (CSS Text 3 § 5.3). Działa wartość anywhere (wiersz wolno złamać między
// dowolnymi dwoma znakami); loose, normal i strict różnią się od auto tylko dla pism CJK, których ta
// wersja nie łamie osobno. Źródło właściwości nie znało.
func lineBreak(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "loose", "normal", "strict", "anywhere":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “text-justify“ (CSS Text 3 § 6.4). Działa wartość none (tekst nie ma miejsc justowania);
// inter-word i inter-character justują jak auto, czyli na spacjach. Źródło właściwości nie znało.
func textJustify(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "none", "inter-word", "inter-character":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “wrap-inside“ (CSS Text 4, #wrap-inside): avoid odsuwa łamanie wewnątrz pudełka liniowego na
// ostateczność. Źródło właściwości nie znało.
// gopdfgo: “-webkit-box-orient“ (CSS Overflow 4 § 4.3, starszy line-clamp; Compat Standard):
// horizontal | vertical | inline-axis | block-axis. Liczy się tylko przy display: -webkit-box.
// Źródło właściwości nie znało.
// pageOrientation (gopdfgo): deskryptor page-orientation reguły @page (CSS Page 3 § 7.2)
func pageOrientation(tokens []Token, _ string) pr.CssProperty {
	switch keyword := getSingleKeyword(tokens); keyword {
	case "upright", "rotate-left", "rotate-right":
		return pr.String(keyword)
	default:
		return nil
	}
}

func boxOrient(tokens []Token, _ string) pr.CssProperty {
	switch keyword := getSingleKeyword(tokens); keyword {
	case "horizontal", "vertical", "inline-axis", "block-axis":
		return pr.String(keyword)
	default:
		return nil
	}
}

func wrapInside(tokens []Token, _ string) pr.CssProperty {
	switch keyword := getSingleKeyword(tokens); keyword {
	case "auto", "avoid":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “white-space-trim“ (CSS Text 4 § 4.2): none | discard-before || discard-after ||
// discard-inner. Wartość obliczona to słowa kluczowe w kolejności z gramatyki, rozdzielone spacją.
// Źródło właściwości nie znało.
func whiteSpaceTrim(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 && getKeyword(tokens[0]) == "none" {
		return pr.String("none")
	}
	order := []string{"discard-before", "discard-after", "discard-inner"}
	seen := map[string]bool{}
	for _, token := range tokens {
		keyword := getKeyword(token)
		if seen[keyword] || !slices.Contains(order, keyword) {
			return nil
		}
		seen[keyword] = true
	}
	var parts []string
	for _, keyword := range order {
		if seen[keyword] {
			parts = append(parts, keyword)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return pr.String(strings.Join(parts, " "))
}

// gopdfgo: “hyphenate-limit-lines“ (CSS Text 4, #hyphenate-limit-lines): no-limit albo nieujemna liczba całkowita
// kolejnych wierszy zakończonych dzieleniem wyrazu. Źródło właściwości nie znało.
func hyphenateLimitLines(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	if number, ok := tokens[0].(pa.Number); ok && number.IsInt() && number.Int() >= 0 {
		return pr.TaggedInt{I: number.Int()}
	}
	if getKeyword(tokens[0]) == "no-limit" {
		return pr.TaggedInt{Tag: pr.None}
	}
	return nil
}

// gopdfgo: “word-space-transform“ (CSS Text 4, #word-space-transform): none | [ space | ideographic-space ] && auto-phrase?
// Wartość obliczona to słowa kluczowe w kolejności z gramatyki. auto-phrase jest przyjmowane, ale
// układ go nie używa (wymaga podziału tekstu na frazy). Źródło właściwości nie znało.
func wordSpaceTransform(tokens []Token, _ string) pr.CssProperty {
	var space, phrase string
	for _, token := range tokens {
		switch keyword := getKeyword(token); keyword {
		case "none":
			if len(tokens) != 1 {
				return nil
			}
			return pr.String("none")
		case "space", "ideographic-space":
			if space != "" {
				return nil
			}
			space = keyword
		case "auto-phrase":
			if phrase != "" {
				return nil
			}
			phrase = keyword
		default:
			return nil
		}
	}
	if space == "" {
		return nil
	}
	return pr.String(strings.TrimSpace(space + " " + phrase))
}

// gopdfgo: “text-autospace“ (CSS Text 4 § 6.4): normal | auto | no-autospace |
// [ ideograph-alpha || ideograph-numeric || punctuation ] || [ insert | replace ].
// Wartość obliczona to słowa kluczowe w kolejności z gramatyki. Źródło właściwości nie znało.
func textAutospace(tokens []Token, _ string) pr.CssProperty {
	if keyword := getSingleKeyword(tokens); keyword == "normal" || keyword == "auto" || keyword == "no-autospace" {
		return pr.String(keyword)
	}
	order := []string{"ideograph-alpha", "ideograph-numeric", "punctuation", "insert", "replace"}
	seen := map[string]bool{}
	for _, token := range tokens {
		keyword := getKeyword(token)
		if !slices.Contains(order, keyword) || seen[keyword] {
			return nil
		}
		seen[keyword] = true
	}
	if seen["insert"] && seen["replace"] || len(seen) == 0 {
		return nil
	}
	var out []string
	for _, keyword := range order {
		if seen[keyword] {
			out = append(out, keyword)
		}
	}
	return pr.String(strings.Join(out, " "))
}

// gopdfgo: “text-wrap-mode“ (CSS Text 4 § 5.1): nowrap wyłącza miękkie łamanie wierszy bez zmiany
// sposobu zwijania spacji. Źródło właściwości nie znało.
func textWrapMode(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "wrap", "nowrap":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “text-wrap-style“ (CSS Text 4 § 5.2). Działa balance; stable i pretty zostawiają
// wybór miejsc łamania jak przy auto, na co norma pozwala. Źródło właściwości nie znało.
func textWrapStyle(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "balance", "stable", "pretty":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “font-synthesis-weight“, “font-synthesis-small-caps“ i “font-synthesis-position“
// (CSS Fonts 4 § 7.2, 7.4, 7.5): auto | none. Źródło tych właściwości nie znało.
func fontSynthesisAutoNone(tokens []Token, _ string) pr.CssProperty {
	switch keyword := getSingleKeyword(tokens); keyword {
	case "auto", "none":
		return pr.String(keyword)
	default:
		return nil
	}
}

// gopdfgo: “font-synthesis-style“ (CSS Fonts 4 § 7.3, wartość oblique-only z CSS Fonts 5):
// auto | none | oblique-only. Źródło właściwości nie znało.
func fontSynthesisStyle(tokens []Token, _ string) pr.CssProperty {
	switch keyword := getSingleKeyword(tokens); keyword {
	case "auto", "none", "oblique-only":
		return pr.String(keyword)
	default:
		return nil
	}
}

// Validation for the “word-break“ property.
func wordBreak(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "normal", "break-all", "break-word":
		// gopdfgo: break-word to dawna wartość, równoważna word-break: normal z overflow-wrap: anywhere
		// (CSS Text 3 § 5.2); źródło ją odrzucało
		return pr.String(keyword)
	case "keep-all":
		// gopdfgo: keep-all różni się od normal tylko dla pism CJK, których ta wersja nie łamie osobno
		return pr.String("normal")
	default:
		return nil
	}
}

// @validator()
// @single_keyword
// Validation for the “text-overflow“ property.
func textOverflow(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "clip", "ellipsis":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
// “position“ property validation.
func position(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if fn, ok := token.(pa.FunctionBlock); ok && fn.Name == "running" && len(fn.Arguments) == 1 {
		if ident, ok := (fn.Arguments)[0].(pa.Ident); ok {
			return pr.BoolString{Bool: true, String: string(ident.Value)}
		}
	}
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "static", "relative", "absolute", "fixed":
		return pr.BoolString{String: keyword}
	case "sticky":
		// gopdfgo: bez przewijania element przyklejany zostaje na swoim miejscu i działa jak relative
		// (CSS Positioned Layout 3 § 3.4); źródło odrzucało tę wartość
		return pr.BoolString{String: "relative"}
	default:
		return nil
	}
}

// @validator()
// “quotes“ property validation.
func quotes(tokens []Token, _ string) pr.CssProperty {
	var opens, closes []string
	if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		switch keyword {
		case "auto":
			return pr.Quotes{Tag: pr.Auto}
		case "none":
			return pr.Quotes{Tag: pr.None}
		case "match-parent": // gopdfgo: CSS Content 3 § 4.1; źródło odrzucało tę wartość
			return pr.Quotes{Tag: pr.MatchParent}
		}
	}
	if len(tokens) > 0 && len(tokens)%2 == 0 {
		// Separate open && close quotes.
		// eg.  ("«", "»", "“", "”")  -> (("«", "“"), ("»", "”"))
		for i := 0; i < len(tokens); i += 2 {
			open, ok1 := tokens[i].(pa.String)
			close_, ok2 := tokens[i+1].(pa.String)
			if ok1 && ok2 {
				opens = append(opens, open.Value)
				closes = append(closes, close_.Value)
			} else {
				return nil
			}
		}
		return pr.Quotes{Open: opens, Close: closes}
	}
	return nil
}

// @validator()
// @singleKeyword
// Validation for the “table-layout“ property
func tableLayout(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "fixed", "auto":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “text-align-all“ property validation.
func textAlignAll(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "left", "right", "center", "justify", "start", "end",
		"-internal-center": // gopdfgo: wartość arkusza przeglądarki dla th (tree.textAlignAll)
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “text-align-last“ property validation.
func textAlignLast(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "left", "right", "center", "justify", "start", "end",
		"-internal-center": // jak w textAlignAll
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// “text-decoration-line“ property validation.
func textDecorationLine(tokens []Token, _ string) pr.CssProperty {
	uniqKeywords := utils.Set{}
	var out pr.Decorations
	valid := true
	for _, token := range tokens {
		keyword := getKeyword(token)
		switch keyword {
		case "underline":
			out |= pr.Underline
		case "overline":
			out |= pr.Overline
		case "line-through":
			out |= pr.LineThrough
		case "blink":
			out |= pr.Blink
		default:
			valid = false
		}
		uniqKeywords.Add(keyword)
	}
	if _, in := uniqKeywords["none"]; len(uniqKeywords) == 1 && in { // then uniqKeywords == {"none"}
		return out
	}
	if valid && len(uniqKeywords) == len(tokens) {
		return out
	}
	return nil
}

// @validator()
// @singleKeyword
// “text-decoration-style“ property validation.
func textDecorationStyle(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "solid", "double", "dotted", "dashed", "wavy":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @single_token
// “text-decoration-thickness“ property validation.
func textDecorationThickness(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]

	length := getLength(token, true, true)
	if !length.IsNone() {
		return length.Tagged()
	}
	switch keyword := getKeyword(token); keyword {
	case "auto":
		return pr.TaggedDim{Tag: pr.Auto}
	case "from-font":
		return pr.TaggedDim{Tag: pr.FromFont}
	}
	return nil
}

// gopdfgo: “box-shadow“ (CSS Backgrounds 3 § 6.1): none albo lista cieni po przecinku; każdy cień to
// opcjonalne inset, 2 do 4 długości (przesunięcie x, y, rozmycie, rozszerzenie) i opcjonalny kolor,
// w dowolnej kolejności grup. Źródło tej właściwości nie znało.
func boxShadow(tokens []Token, _ string) pr.CssProperty { return shadowList(tokens, 4) }

// shadowList czyta listę cieni, z których każdy ma najwyżej maxLengths długości.
func shadowList(tokens []Token, maxLengths int) pr.CssProperty {
	if getSingleKeyword(tokens) == "none" {
		return pr.BoxShadows{}
	}
	var out pr.BoxShadows
	for _, part := range pa.SplitOnComma(tokens) {
		shadow := pr.BoxShadow{Color: pr.Color{Type: pa.ColorCurrentColor}}
		var lengths []pr.Dimension
		hasColor, lengthsDone := false, false
		for _, token := range part {
			if _, isSpace := token.(pa.Whitespace); isSpace {
				continue
			}
			if getKeyword(token) == "inset" {
				if shadow.Inset {
					return nil
				}
				shadow.Inset = true
				lengthsDone = len(lengths) != 0
				continue
			}
			if length := getLength(token, true, false); !length.IsNone() {
				if lengthsDone || len(lengths) == maxLengths {
					return nil
				}
				lengths = append(lengths, length)
				continue
			}
			color := pa.ParseColor(token)
			if color.IsNone() || hasColor {
				return nil
			}
			shadow.Color, hasColor = pr.Color(color), true
			lengthsDone = len(lengths) != 0
		}
		if len(lengths) < 2 {
			return nil
		}
		shadow.X, shadow.Y = lengths[0], lengths[1]
		if len(lengths) > 2 {
			if lengths[2].Value < 0 {
				return nil
			}
			shadow.Blur = lengths[2]
		}
		if len(lengths) > 3 {
			shadow.Spread = lengths[3]
		}
		out = append(out, shadow)
	}
	return out
}

// gopdfgo: “text-shadow“ (CSS Text Decoration 3 § 4): jak box-shadow, ale bez inset i bez rozszerzenia.
func textShadow(tokens []Token, _ string) pr.CssProperty {
	// najwyżej trzy długości: text-shadow nie ma rozszerzenia, także zerowego
	shadows, ok := shadowList(tokens, 3).(pr.BoxShadows)
	if !ok {
		return nil
	}
	for _, shadow := range shadows {
		if shadow.Inset {
			return nil
		}
	}
	return shadows
}

// gopdfgo: “aspect-ratio“ (CSS Sizing 4 § 5.1): auto || <liczba> [ / <liczba> ]. Wynik to stosunek szerokości
// do wysokości; 0 oznacza auto (także proporcję zdegenerowaną), wartość ujemna to "auto <proporcja>".
// Źródło tej właściwości nie znało.
func aspectRatio(tokens []Token, _ string) pr.CssProperty {
	var numbers []pr.Float
	auto, slash := false, false
	for _, token := range tokens {
		switch t := token.(type) {
		case pa.Ident:
			if utils.AsciiLower(string(t.Value)) != "auto" || auto {
				return nil
			}
			auto = true
		case pa.Number:
			if t.ValueF < 0 || len(numbers) == 2 || (len(numbers) == 1 && !slash) {
				return nil
			}
			numbers = append(numbers, pr.Float(t.ValueF))
		case pa.Literal:
			if t.Value != "/" || slash || len(numbers) != 1 {
				return nil
			}
			slash = true
		default:
			return nil
		}
	}
	var ratio pr.Float
	switch {
	case len(numbers) == 0 && auto:
		return pr.Float(0)
	case len(numbers) == 1 && !slash:
		ratio = numbers[0]
	case len(numbers) == 2:
		if numbers[1] == 0 {
			return pr.Float(0)
		}
		ratio = numbers[0] / numbers[1]
	default:
		return nil
	}
	if auto {
		// "auto <proporcja>": elementy zastępowane z własną proporcją ją zachowują; zapis ze znakiem minus
		return -ratio
	}
	return ratio
}

// gopdfgo: “contain“ (CSS Containment 1 § 2): none | strict | content | [size || layout || style || paint],
// oraz inline-size z poziomu 2. Wartość obliczona to słowa w stałej kolejności; strict i content
// są rozwijane. Źródło tej właściwości nie znało.
func contain(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, token := range tokens {
		keyword := getKeyword(token)
		switch keyword {
		case "none", "strict", "content":
			if len(tokens) != 1 {
				return nil
			}
			switch keyword {
			case "strict":
				return pr.String("size layout style paint")
			case "content":
				return pr.String("layout style paint")
			}
			return pr.String("none")
		case "size", "inline-size", "layout", "style", "paint":
			if seen[keyword] || (keyword == "size" && seen["inline-size"]) || (keyword == "inline-size" && seen["size"]) {
				return nil
			}
			seen[keyword] = true
		default:
			return nil
		}
	}
	var parts []string
	for _, keyword := range [...]string{"size", "inline-size", "layout", "style", "paint"} {
		if seen[keyword] {
			parts = append(parts, keyword)
		}
	}
	return pr.String(strings.Join(parts, " "))
}

// gopdfgo: “outline-offset“ (CSS UI 4 § 3.2): długość, także ujemna; źródło tej właściwości nie znało.
func outlineOffset(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	l := getLength(tokens[0], true, false)
	if l.IsNone() {
		return nil
	}
	return l.Tagged()
}

// @validator()
// @singleToken
// “text-indent“ property validation.
//
// gopdfgo: składnia <length-percentage> && hanging? && each-line? (CSS Text 3 § 7.1), części w dowolnej
// kolejności. Źródło przyjmowało samą długość, więc deklaracja ze słowem kluczowym przepadała.
func textIndent(tokens []Token, _ string) pr.CssProperty {
	var (
		out       pr.TextIndent
		hasLength bool
	)
	for _, token := range tokens {
		switch getKeyword(token) {
		case "hanging":
			if out.Hanging {
				return nil
			}
			out.Hanging = true
		case "each-line":
			if out.EachLine {
				return nil
			}
			out.EachLine = true
		default:
			l := getLength(token, true, true)
			if l.IsNone() || hasLength {
				return nil
			}
			out.TaggedDim, hasLength = l.Tagged(), true
		}
	}
	if !hasLength {
		return nil
	}
	return out
}

// @validator()
// @singleKeyword
// “text-align“ property validation.
func textTransform(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "none", "uppercase", "lowercase", "capitalize", "full-width",
		"math-auto": // gopdfgo: wartość z CSS Text 4, #valdef-text-transform-math-auto, nieznana w źródle
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
// Validation for the “vertical-align“ property
func verticalAlign(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	length := getLength(token, true, true)
	if !length.IsNone() {
		return length.Tagged()
	}
	switch tag := getKeywordT(token); tag {
	case pr.Baseline, pr.Middle, pr.Sub, pr.Super, pr.TextTop, pr.TextBottom, pr.Top, pr.Bottom:
		return pr.TaggedDim{Tag: tag}
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “visibility“ property validation.
func visibility(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "visible", "hidden", "collapse":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “white-space“ property validation.
func whiteSpace(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeywordT(tokens)
	switch keyword {
	case pr.Normal, pr.Pre, pr.Nowrap, pr.PreWrap, pr.PreLine, pr.BreakSpaces:
		return keyword
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “overflow-wrap“ property validation.
func overflowWrap(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "anywhere", "normal", "break-word":
		return pr.String(keyword)
	default:
		return nil
	}
}

// Validation for “footnote-display“.
func footnoteDisplay(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "block", "inline", "compact":
		return pr.String(keyword)
	default:
		return nil
	}
}

// Validation for “footnote-policy“.
func footnotePolicy(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "line", "block":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleToken
// “flex-basis“ property validation.
func flexBasis(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	basis := widthHeight(tokens, "")
	if basis != nil {
		return basis
	}
	if getKeyword(token) == "content" {
		return pr.TagToV(pr.Content)
	}
	return nil
}

// @validator()
// @singleKeyword
// “flex-direction“ property validation.
func flexDirection(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "row", "row-reverse", "column", "column-reverse":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator("flex-grow")
// @validator("flex-shrink")
// @singleToken
func flexGrowShrink(tokens []Token, _ string) pr.CssProperty {
	if f, ok := _flexGrowShrink(tokens); ok {
		return pr.Float(f)
	}
	return nil
}

func _flexGrowShrink(tokens []Token) (pr.Fl, bool) {
	if len(tokens) != 1 {
		return 0, false
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok {
		// gopdfgo: wartości ujemne są nieprawidłowe (CSS Flexbox 1 § 7.2); źródło je przyjmowało
		if number.ValueF < 0 {
			return 0, false
		}
		return number.ValueF, true
	}
	// gopdfgo: calc() o wyniku liczbowym, także calc(infinity); wartość ujemna przycinana do zera,
	// nieskończoność do największej skończonej (CSS Values 4 § 10.12, § 10.9); źródło calc() odrzucało
	if function, ok := token.(pa.FunctionBlock); ok {
		node := parseCalcFunction(function)
		if node == nil {
			return 0, false
		}
		result, err := node.Resolve(func(v pr.Float, _ pr.Unit) pr.Float { return v })
		if err != nil || !result.IsNumber {
			return 0, false
		}
		// gopdfgo: NaN najwyższego poziomu działa jak 0 (CSS Values 4 § 10.9)
		value := max(0, float64(result.Pixels.NaNToZero()))
		if math.IsInf(value, 1) {
			value = math.MaxFloat32
		}
		return pr.Fl(value), true
	}
	return 0, false
}

// Parse “inflexible-breadth“.
func parseInflexibleBreadth(token Token) pr.TaggedDim {
	keyword := getKeyword(token)
	switch keyword {
	case "auto":
		return pr.TagToV(pr.Auto)
	case "min-content":
		return pr.TagToV(pr.MinContent)
	case "max-content":
		return pr.TagToV(pr.MaxContent)
	case "":
		length := getLength(token, false, true)
		if !length.IsNone() {
			return length.Tagged()
		}
	}

	return pr.TaggedDim{}
}

// Parse “track-breadth“.
func parseTrackBreadth(token Token) pr.TaggedDim {
	if dim, ok := token.(pa.Dimension); ok && dim.ValueF >= 0 && dim.Unit == "fr" {
		return pr.NewDim(pr.Float(dim.ValueF), pr.Fr).Tagged()
	}
	return parseInflexibleBreadth(token)
}

// Parse “track-size“.
func parseTrackSize(token Token) pr.GridDims {
	trackBreadth := parseTrackBreadth(token)
	if !trackBreadth.IsNone() {
		return pr.NewGridDimsValue(trackBreadth)
	}
	name, args := pa.ParseFunction(token)
	if name == "minmax" {
		if len(args) == 2 {
			inflexibleBreadth := parseInflexibleBreadth(args[0])
			trackBreadth := parseTrackBreadth(args[1])
			if !inflexibleBreadth.IsNone() && !trackBreadth.IsNone() {
				return pr.NewGridDimsMinmax(inflexibleBreadth, trackBreadth)
			}
		}
	} else if name == "fit-content" {
		if len(args) == 1 {
			length := getLength(args[0], false, true)
			if !length.IsNone() {
				return pr.NewGridDimsFitcontent(length)
			}
		}
	}

	return pr.GridDims{}
}

// Parse “fixed-size“.
func parseFixedSize(token Token) pr.GridDims {
	length := getLength(token, false, true)
	if !length.IsNone() {
		return pr.NewGridDimsValue(length.Tagged())
	}
	name, args := pa.ParseFunction(token)
	if name == "minmax" && len(args) == 2 {
		length := getLength(args[0], false, true)
		if !length.IsNone() {
			trackBreadth := parseTrackBreadth(args[1])
			if !trackBreadth.IsNone() {
				return pr.NewGridDimsMinmax(length.Tagged(), trackBreadth)
			}
		}
		keyword := getKeyword(args[0])
		if keyword == "min-content" || keyword == "max-content" || keyword == "auto" || !length.IsNone() {
			fixedBreadth := getLength(args[1], false, true)
			if !fixedBreadth.IsNone() {
				v1 := length.Tagged()
				if v1.IsNone() {
					v1 = pr.TagToV(pr.NewKeyword(keyword))
				}
				return pr.NewGridDimsMinmax(v1, fixedBreadth.Tagged())
			}
		}
	}

	return pr.GridDims{}
}

// parse “line-names“, returning nil if invalid,
// but an empty list for '[]'
func parseLineNames(arg Token) []string {
	if arg, ok := arg.(pa.SquareBracketsBlock); ok {
		names := []string{}
		for _, token := range arg.Arguments {
			if ident, ok := token.(pa.Ident); ok {
				names = append(names, ident.Value)
			} else if _, ok := token.(pa.Whitespace); ok {
				continue
			} else {
				return nil
			}
		}
		return names
	}

	return nil
}

// @property("grid-auto-columns")
// @property("grid-auto-rows")
// “grid-auto-columns“ and “grid-auto-rows“ properties validation.
func gridAuto(tokens []Token, _ string) pr.CssProperty {
	var returnTokens pr.GridAuto
	for _, token := range tokens {
		trackSize := parseTrackSize(token)
		if trackSize.IsNone() {
			return nil
		}
		returnTokens = append(returnTokens, trackSize)
	}
	return returnTokens
}

// @property()
// “grid-auto-flow“ property validation.
func gridAutoFlow(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		keyword := getKeyword(tokens[0])
		switch keyword {
		case "row", "column":
			return pr.Strings{keyword}
		case "dense":
			return pr.Strings{keyword, "row"}
		}
	} else if len(tokens) == 2 {
		keywords := [2]string{getKeyword(tokens[0]), getKeyword(tokens[1])}
		switch keywords {
		case [2]string{"dense", "row"}, [2]string{"dense", "column"}, [2]string{"row", "dense"}, [2]string{"column", "dense"}:
			return pr.Strings(keywords[:])
		}
	}
	return nil
}

func parseRepeat(token Token, acceptAutoFit bool) (int, bool) {
	if nb, ok := token.(pa.Number); ok && nb.IsInt() && nb.ValueF >= 1 {
		return nb.Int(), true
	}
	switch getKeyword(token) {
	case "auto-fill":
		return pr.RepeatAutoFill, true
	case "auto-fit":
		if acceptAutoFit {
			return pr.RepeatAutoFit, true
		}
	}
	return 0, false
}

// [tokens] start right after 'subgrid'
func parseSubgrid(tokens []Token) ([]pr.GridSpec, bool) {
	var subgrid []pr.GridSpec
	for _, token := range tokens {
		lineNames := parseLineNames(token)
		if lineNames != nil {
			subgrid = append(subgrid, pr.GridNames(lineNames))
			continue
		}

		name, args := pa.ParseFunction(token)
		if !(name == "repeat" && len(args) >= 2) {
			return nil, false
		}

		reapeat, ok := parseRepeat(args[0], false)
		if !ok { // invalid
			return nil, false
		}
		var names [][]string
		for _, arg := range args[1:] {
			lineNames := parseLineNames(arg)
			if lineNames != nil {
				names = append(names, lineNames)
			}
		}
		subgrid = append(subgrid, pr.GridNameRepeat{Repeat: reapeat, Names: names})
	}
	return subgrid, true
}

// @property("grid-template-columns")
// @property("grid-template-rows")
// “grid-template-columns“ and “grid-template-rows“ validation.
func gridTemplate(tokens []Token, _ string) pr.CssProperty {
	if v, ok := gridTemplateImpl(tokens); ok {
		return v
	}
	return nil
}

func gridTemplateImpl(tokens []Token) (out pr.GridTemplate, _ bool) {
	if len(tokens) == 0 {
		return out, false
	}
	if len(tokens) == 1 && getKeyword(tokens[0]) == "none" {
		return pr.GridTemplate{Tag: pr.None}, true
	}
	if getKeyword(tokens[0]) == "subgrid" {
		if subgrid, ok := parseSubgrid(tokens[1:]); ok {
			return pr.GridTemplate{Tag: pr.Subgrid, Names: subgrid}, true
		}
		return out, false
	}

	var (
		returnTokens       []pr.GridSpec
		includesAutoRepeat = false
		includesTrack      = false
		lastIsLineName     = false
	)
	for _, token := range tokens {
		lineNames := parseLineNames(token)
		if lineNames != nil {
			if lastIsLineName {
				return out, false
			}
			lastIsLineName = true
			returnTokens = append(returnTokens, pr.GridNames(lineNames))
			continue
		}
		fixedSize := parseFixedSize(token)
		if !fixedSize.IsNone() {
			if !lastIsLineName {
				returnTokens = append(returnTokens, pr.GridNames{})
			}
			lastIsLineName = false
			returnTokens = append(returnTokens, fixedSize)
			continue
		}
		trackSize := parseTrackSize(token)
		if !trackSize.IsNone() {
			if !lastIsLineName {
				returnTokens = append(returnTokens, pr.GridNames{})
			}
			lastIsLineName = false
			returnTokens = append(returnTokens, trackSize)
			includesTrack = true
			continue
		}
		name, args := pa.ParseFunction(token)
		if name == "repeat" && len(args) >= 2 {
			number, ok := parseRepeat(args[0], true)
			if !ok {
				return out, false
			}
			if number <= -1 { // auto-repeat
				if includesAutoRepeat {
					return out, false
				}
				includesAutoRepeat = true
			}

			var (
				namesAndSizes        []pr.GridSpec
				repeatLastIsLineName = false
			)
			for _, arg := range args[1:] {
				lineNames = parseLineNames(arg)
				if lineNames != nil {
					if repeatLastIsLineName {
						return out, false
					}
					namesAndSizes = append(namesAndSizes, pr.GridNames(lineNames))
					repeatLastIsLineName = true
					continue
				}
				// fixed-repead
				fixedSize = parseFixedSize(arg)
				if !fixedSize.IsNone() {
					if !repeatLastIsLineName {
						namesAndSizes = append(namesAndSizes, pr.GridNames{})
					}
					repeatLastIsLineName = false
					namesAndSizes = append(namesAndSizes, fixedSize)
					continue
				}
				// track-repeat
				trackSize = parseTrackSize(arg)
				if !trackSize.IsNone() {
					includesTrack = true
					if !repeatLastIsLineName {
						namesAndSizes = append(namesAndSizes, pr.GridNames{})
					}
					repeatLastIsLineName = false
					namesAndSizes = append(namesAndSizes, trackSize)
					continue
				}
				return out, false
			}
			if !lastIsLineName {
				returnTokens = append(returnTokens, pr.GridNames{})
			}
			lastIsLineName = false
			if !repeatLastIsLineName {
				namesAndSizes = append(namesAndSizes, pr.GridNames{})
			}
			returnTokens = append(returnTokens, pr.GridRepeat{Names: namesAndSizes, Repeat: number})
			continue
		}
		return out, false
	}
	if includesAutoRepeat && includesTrack {
		return out, false
	}
	if !lastIsLineName {
		returnTokens = append(returnTokens, pr.GridNames{})
	}
	return pr.GridTemplate{Names: returnTokens}, true
}

// @property()
// “grid-template-areas“ property validation.
func gridTemplateAreas(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 && getKeyword(tokens[0]) == "none" {
		return pr.GridTemplateAreas{}
	}
	var gridAreas pr.GridTemplateAreas
	for _, token := range tokens {
		s, ok := token.(pa.String)
		if !ok {
			return nil
		}
		componentValues := pa.Tokenize([]byte(s.Value), true)
		var (
			row       []string
			lastIsDot = false
		)
		for _, value := range componentValues {
			switch value := value.(type) {
			case pa.Ident:
				row = append(row, value.Value)
				lastIsDot = false
			case pa.Literal:
				if value.Value != "." {
					return nil
				}
				if lastIsDot {
					continue
				}
				row = append(row, "")
				lastIsDot = true
			case pa.Whitespace:
				lastIsDot = false
			default:
				return nil
			}
		}
		if len(row) == 0 {
			return nil
		}
		gridAreas = append(gridAreas, row)
	}

	// check row / column have the same sizes
	L := len(gridAreas[0])
	for _, other := range gridAreas {
		if len(other) != L {
			return nil
		}
	}
	// check areas are continuous rectangles
	coordinates := make(map[[2]int]bool)
	areas := make(map[string]bool)
	for y, row := range gridAreas {
		for x, area := range row {
			if in := coordinates[[2]int{x, y}]; in || area == "" {
				continue
			}
			if in := areas[area]; in {
				return nil
			}
			areas[area] = true
			coordinates[[2]int{x, y}] = true
			nx := x
			hasBroken := false
			for index, narea := range row[x+1:] {
				nx = index + x + 1
				if narea != area {
					hasBroken = true
					break
				}
				coordinates[[2]int{nx, y}] = true
			}
			if !hasBroken {
				nx += 1
			}
			for ny := y + 1; ny < len(gridAreas); ny++ {
				nrow := gridAreas[ny]
				if set := utils.NewSet(nrow[x:nx]...); len(set) == 1 && set.Has(area) {
					for nnx := x; nnx < nx; nnx++ {
						coordinates[[2]int{nnx, ny}] = true
					}
				} else {
					break
				}
			}
		}
	}
	return gridAreas
}

// @property("grid-row-start")
// @property("grid-row-end")
// @property("grid-column-start")
// @property("grid-column-end")
// “grid-[row|column]-[start—end]“ properties validation.
func gridLine(tokens []Token, _ string) pr.CssProperty {
	v, ok := gridLineImpl(tokens)
	if ok {
		return v
	}
	return nil
}

func gridLineImpl(tokens []Token) (pr.GridLine, bool) {
	if len(tokens) == 1 {
		token := tokens[0]
		if keyword := getKeyword(token); keyword != "" {
			if keyword == "auto" {
				return pr.GridLine{Tag: pr.Auto}, true
			} else if keyword != "span" {
				return pr.GridLine{Ident: token.(pa.Ident).Value}, true
			}
		} else if number, ok := token.(pa.Number); ok && number.IsInt() && number.ValueF != 0 {
			return pr.GridLine{Val: number.Int()}, true
		}
		return pr.GridLine{}, false
	}
	var (
		number int
		ident  string
		span   pr.Keyword
	)

	for _, token := range tokens {
		if keyword := getKeyword(token); keyword != "" {
			if keyword == "auto" {
				return pr.GridLine{}, false
			}
			if keyword == "span" {
				if span == 0 {
					span = pr.Span
					continue
				}
			} else if ident == "" {
				ident = token.(pa.Ident).Value
				continue
			}
		} else if nbT, ok := token.(pa.Number); ok && nbT.IsInt() && nbT.ValueF != 0 {
			if number == 0 {
				number = nbT.Int()
				continue
			}
		}
		return pr.GridLine{}, false
	}
	if span != 0 {
		if number < 0 {
			return pr.GridLine{}, false
		} else if ident != "" || number != 0 {
			return pr.GridLine{Tag: span, Val: number, Ident: ident}, true
		}
	} else if number != 0 {
		return pr.GridLine{Tag: span, Val: number, Ident: ident}, true
	}

	return pr.GridLine{}, false
}

// @validator()
// @singleToken
func order(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok && number.IsInt() {
		return pr.Int(number.Int())
	}
	return nil
}

// @validator()
// @singleKeyword
// “flex-wrap“ property validation.
func flexWrap(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "nowrap", "wrap", "wrap-reverse":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator()
// @singleKeyword
// “justify-content“ property validation.
func justifyContent(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Center, pr.SpaceBetween, pr.SpaceAround, pr.SpaceEvenly,
			pr.Stretch, pr.Normal, pr.FlexStart, pr.FlexEnd,
			pr.Start, pr.End, pr.Left, pr.Right:
			return pr.JustifyOrAlign{keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.FlexStart, pr.FlexEnd, pr.Left,
				pr.Right:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator()
// “align-items“ property validation.
func justifyItems(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Normal, pr.Stretch, pr.Center, pr.Start, pr.End, pr.SelfStart,
			pr.SelfEnd, pr.FlexStart, pr.FlexEnd, pr.Left, pr.Right,
			pr.Legacy:
			return pr.JustifyOrAlign{keyword}
		case pr.Baseline:
			return pr.JustifyOrAlign{pr.First, keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.SelfStart, pr.SelfEnd,
				pr.FlexStart, pr.FlexEnd, pr.Left, pr.Right:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Baseline {
			if kw2 == pr.First || kw2 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Baseline {
			if kw1 == pr.First || kw1 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Legacy {
			if kw2 == pr.Left || kw2 == pr.Right || kw2 == pr.Center {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Legacy {
			if kw1 == pr.Left || kw1 == pr.Right || kw1 == pr.Center {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator()
// align-items property validation.
func justifySelf(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Auto, pr.Normal, pr.Stretch, pr.Center, pr.Start, pr.End,
			pr.SelfStart, pr.SelfEnd, pr.FlexStart, pr.FlexEnd, pr.Left,
			pr.Right:
			return pr.JustifyOrAlign{keyword}
		case pr.Baseline:
			return pr.JustifyOrAlign{pr.First, keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.SelfStart, pr.SelfEnd,
				pr.FlexStart, pr.FlexEnd, pr.Left, pr.Right:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Baseline {
			if kw2 == pr.First || kw2 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Baseline {
			if kw1 == pr.First || kw1 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator()
// align-items property validation.
func alignItems(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Normal, pr.Stretch, pr.Center, pr.Start, pr.End, pr.SelfStart,
			pr.SelfEnd, pr.FlexStart, pr.FlexEnd:
			return pr.JustifyOrAlign{keyword}
		case pr.Baseline:
			return pr.JustifyOrAlign{pr.First, keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.SelfStart, pr.SelfEnd,
				pr.FlexStart, pr.FlexEnd:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Baseline {
			if kw2 == pr.First || kw2 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Baseline {
			if kw1 == pr.First || kw1 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator()
// @singleKeyword
// align-self property validation.
func alignSelf(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Auto, pr.Normal, pr.Stretch, pr.Center, pr.Start, pr.End,
			pr.SelfStart, pr.SelfEnd, pr.FlexStart, pr.FlexEnd:
			return pr.JustifyOrAlign{keyword}
		case pr.Baseline:
			return pr.JustifyOrAlign{pr.First, keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.SelfStart, pr.SelfEnd,
				pr.FlexStart, pr.FlexEnd:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Baseline {
			if kw2 == pr.First || kw2 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Baseline {
			if kw1 == pr.First || kw1 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator()
// align-content property validation.
func alignContent(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) == 1 {
		switch keyword := getKeywordT(tokens[0]); keyword {
		case pr.Center, pr.SpaceBetween, pr.SpaceAround, pr.SpaceEvenly,
			pr.Stretch, pr.Normal, pr.FlexStart, pr.FlexEnd,
			pr.Start, pr.End:
			return pr.JustifyOrAlign{keyword}
		case pr.Baseline:
			return pr.JustifyOrAlign{pr.First, keyword}
		}
	} else if len(tokens) == 2 {
		kw1, kw2 := getKeywordT(tokens[0]), getKeywordT(tokens[1])
		if kw1 == pr.Safe || kw1 == pr.Unsafe {
			switch kw2 {
			case pr.Center, pr.Start, pr.End, pr.FlexStart, pr.FlexEnd:
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw1 == pr.Baseline {
			if kw2 == pr.First || kw2 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		} else if kw2 == pr.Baseline {
			if kw1 == pr.First || kw1 == pr.Last {
				return pr.JustifyOrAlign{kw1, kw2}
			}
		}
	}
	return nil
}

// @validator(unstable=true)
// @singleKeyword
// Validation for “image-rendering“.
func imageRendering(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "crisp-edges", "pixelated":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @property(unstable=True)
// Validation for “image-orientation“.
func imageOrientation(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	if keyword == "none" || keyword == "from-image" {
		return pr.SBoolFloat{String: keyword}
	}
	var (
		angle             pr.Fl
		flip              bool
		hasAngle, hasFlip bool
	)
	for _, token := range tokens {
		keyword = getKeyword(token)
		if keyword == "flip" {
			if hasFlip {
				return nil
			}
			flip, hasFlip = true, true
			continue
		}
		if !hasAngle {
			var ok bool
			angle, ok = getAngle(token)
			hasAngle = true
			if ok {
				continue
			}
		}
		return nil
	}

	return pr.SBoolFloat{Float: angle, Bool: flip}
}

// @validator(unstable=true)
// “size“ property validation.
// See http://www.w3.org/TR/css3-page/#page-size-prop
func size(tokens []Token, _ string) pr.CssProperty {
	var (
		lengths        []pr.Dimension
		keywords       []string
		lengthsNotNone bool = true
	)
	for _, token := range tokens {
		length, keyword := getLength(token, false, false), getKeyword(token)
		lengthsNotNone = lengthsNotNone && !length.IsNone()
		lengths = append(lengths, length)
		keywords = append(keywords, keyword)
	}

	if lengthsNotNone {
		if len(lengths) == 1 {
			return pr.Point{lengths[0], lengths[0]}
		} else if len(lengths) == 2 {
			return pr.Point{lengths[0], lengths[1]}
		}
	}

	if len(keywords) == 1 {
		keyword := keywords[0]
		if psize, in := pr.PageSizes[keyword]; in {
			return psize
		} else if keyword == "auto" {
			return pr.PageOrientationAuto
		} else if keyword == "portrait" {
			return pr.PageOrientationPortrait
		} else if keyword == "landscape" {
			return pr.PageOrientationLandscape
		}
	}

	if len(keywords) == 2 {
		var orientation, pageSize string
		if keywords[0] == "portrait" || keywords[0] == "landscape" {
			orientation, pageSize = keywords[0], keywords[1]
		} else if keywords[1] == "portrait" || keywords[1] == "landscape" {
			pageSize, orientation = keywords[0], keywords[1]
		}
		if widthHeight, in := pr.PageSizes[pageSize]; in {
			if orientation == "portrait" {
				return widthHeight
			} else {
				return pr.Point{widthHeight[1], widthHeight[0]}
			}
		}
	}
	return nil
}

// @validator(proprietary=true)
// @singleToken
// Validation for “anchor“.
func anchor(tokens []Token, _ string) (out pr.CssProperty) {
	if len(tokens) != 1 {
		return
	}
	token := tokens[0]
	if getKeyword(token) == "none" {
		return pr.String("none")
	}
	name, args := pa.ParseFunction(token)
	if name != "" {
		if len(args) == 1 {
			if ident, ok := args[0].(pa.Ident); ok && name == "attr" {
				return pr.AttrData{Name: string(ident.Value)}
			}
		}
	}
	return
}

// @validator(proprietary=true, wantsBaseUrl=true)
// @singleToken
// Validation for “link“.
func link(tokens []Token, baseUrl string) (out pr.CssProperty, err error) {
	if len(tokens) != 1 {
		return
	}
	token := tokens[0]
	if getKeyword(token) == "none" {
		return pr.TaggedString{Tag: pr.None}, nil
	}

	parsedUrl, _, err := getUrl(token, baseUrl)
	if err != nil {
		return
	}
	if !parsedUrl.IsNone() {
		return parsedUrl, nil
	}
	name, args := pa.ParseFunction(token)
	if name == "attr" && len(args) == 1 {
		if ident, ok := args[0].(pa.Ident); ok {
			return pr.TaggedString{Tag: pr.Attr, S: string(ident.Value)}, nil
		}
	}
	return
}

// @validator()
// @singleToken
// Validation for “tab-size“.
// See https://www.w3.org/TR/css-text-3/#tab-size
func tabSize(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok {
		// gopdfgo: dowolna liczba nieujemna, nie tylko całkowita (CSS Text 3 § 4.2)
		if number.ValueF >= 0 { // no unit means multiple of space width
			return pr.NewDim(pr.Float(number.ValueF), 0).Tagged()
		}
	}
	return getLength(token, false, false).Tagged()
}

// @validator(unstable=true)
// @singleToken
// Validation for “hyphens“.
func hyphens(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	switch keyword {
	case "none", "manual", "auto":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator(unstable=true)
// @singleToken
// Validation for “hyphenate-character“.
func hyphenateCharacter(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	keyword := getKeyword(token)
	if keyword == "auto" {
		return pr.String("‐")
	} else if str, ok := token.(pa.String); ok {
		return pr.String(str.Value)
	}
	return nil
}

// @validator(unstable=true)
// @singleToken
// Validation for “hyphenate-limit-zone“.
func hyphenateLimitZone(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	d := getLength(token, false, true)
	if d.IsNone() {
		return nil
	}
	return d.Tagged()
}

// @validator(unstable=true)
// Validation for “hyphenate-limit-chars“.
func hyphenateLimitChars(tokens []Token, _ string) pr.CssProperty {
	switch len(tokens) {
	case 1:
		token := tokens[0]
		keyword := getKeyword(token)
		if keyword == "auto" {
			return pr.Limits{Total: 5, Left: 2, Right: 2}
		} else if number, ok := token.(pa.Number); ok && number.IsInt() {
			return pr.Limits{Total: number.Int(), Left: 2, Right: 2}
		}
	case 2:
		total, left := tokens[0], tokens[1]
		totalKeyword := getKeyword(total)
		leftKeyword := getKeyword(left)
		if totalNumber, ok := total.(pa.Number); ok && totalNumber.IsInt() {
			if leftNumber, ok := left.(pa.Number); ok && leftNumber.IsInt() {
				return pr.Limits{Total: totalNumber.Int(), Left: leftNumber.Int(), Right: leftNumber.Int()}
			} else if leftKeyword == "auto" {
				return pr.Limits{Total: totalNumber.Int(), Left: 2, Right: 2}
			}
		} else if totalKeyword == "auto" {
			if leftNumber, ok := left.(pa.Number); ok && leftNumber.IsInt() {
				return pr.Limits{Total: 5, Left: leftNumber.Int(), Right: leftNumber.Int()}
			} else if leftKeyword == "auto" {
				return pr.Limits{Total: 5, Left: 2, Right: 2}
			}
		}
	case 3:
		total, left, right := tokens[0], tokens[1], tokens[2]
		totalNumber, okT := total.(pa.Number)
		leftNumber, okL := left.(pa.Number)
		rightNumber, okR := right.(pa.Number)
		if ((okT && totalNumber.IsInt()) || getKeyword(total) == "auto") &&
			((okL && leftNumber.IsInt()) || getKeyword(left) == "auto") &&
			((okR && rightNumber.IsInt()) || getKeyword(right) == "auto") {
			totalInt := 5
			if okT {
				totalInt = totalNumber.Int()
			}
			leftInt := 2
			if okL {
				leftInt = leftNumber.Int()
			}
			rightInt := 2
			if okR {
				rightInt = rightNumber.Int()
			}
			return pr.Limits{Total: totalInt, Left: leftInt, Right: rightInt}
		}
	}
	return nil
}

// @validator(proprietary=true)
// @singleToken
// Validation for “lang“.
func lang(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if getKeyword(token) == "none" {
		return pr.TaggedString{Tag: pr.None}
	}
	name, args := pa.ParseFunction(token)
	if name != "" {
		if len(args) == 1 {
			if ident, ok := args[0].(pa.Ident); ok && name == "attr" {
				return pr.TaggedString{Tag: pr.Attr, S: ident.Value}
			}
		}
	} else if str, ok := token.(pa.String); ok {
		return pr.TaggedString{S: str.Value}
	}
	return nil
}

// @validator(unstable=true)
// Validation for “bookmark-label“.
func bookmarkLabel(tokens []Token, baseUrl string) (out pr.CssProperty, err error) {
	parsedTokens := make(pr.ContentProperties, len(tokens))
	for index, v := range tokens {
		parsedTokens[index], err = getContentListToken(v, baseUrl)
		if err != nil {
			return nil, err
		}
		if parsedTokens[index].IsNone() {
			return nil, nil
		}
	}
	return parsedTokens, nil
}

// @validator(unstable=true)
// @singleToken
// Validation for “bookmark-level“.
func bookmarkLevel(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if number, ok := token.(pa.Number); ok && number.IsInt() && number.Int() >= 1 {
		return pr.TaggedInt{I: number.Int()}
	} else if getKeyword(token) == "none" {
		return pr.TaggedInt{Tag: pr.None}
	}
	return nil
}

// @validator(unstable=True)
// @single_keyword
// Validation for “bookmark-state“.
func bookmarkState(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "open", "closed":
		return pr.String(keyword)
	default:
		return nil
	}
}

// @validator(unstable=true)
// @commaSeparatedList
// Validation for “string-set“.
func _stringSet(tokens []Token, baseUrl string) (out pr.SContent, err error) {
	// Spec asks for strings after custom keywords, but we allow content-lists
	if len(tokens) >= 2 {
		varName := getCustomIdent(tokens[0])
		if varName == "" {
			return
		}
		parsedTokens := make([]pr.ContentProperty, len(tokens)-1)
		for i, token := range tokens[1:] {
			parsedTokens[i], err = getContentListToken(token, baseUrl)
			if err != nil {
				return
			}
			if parsedTokens[i].IsNone() {
				return
			}
		}
		return pr.SContent{String: varName, Contents: parsedTokens}, nil
	} else if len(tokens) > 0 && getKeyword(tokens[0]) == "none" {
		return pr.SContent{String: "none"}, nil
	}
	return
}

func stringSet(tokens []Token, baseUrl string) (pr.CssProperty, error) {
	var out pr.StringSet
	for _, part := range pa.SplitOnComma(tokens) {
		result, err := _stringSet(pa.RemoveWhitespace(part), baseUrl)
		if err != nil {
			return nil, err
		}
		if result.IsNone() {
			return nil, nil
		}
		out.Contents = append(out.Contents, result)
	}
	return out, nil
}

// @validator()
func transform(tokens []Token, _ string) (pr.CssProperty, error) {
	if getSingleKeyword(tokens) == "none" {
		return pr.Transforms{}, nil
	}
	out := make(pr.Transforms, len(tokens))
	var err error
	for index, v := range tokens {
		out[index], err = transformFunction(v)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// @property()
// @single_token
// “box-ellipsis“ property validation.
func blockEllipsis(tokens []Token, _ string) pr.CssProperty {
	if v, ok := blockEllipsis_(tokens); ok {
		return v
	}
	return nil
}

func blockEllipsis_(tokens []Token) (out pr.TaggedString, ok bool) {
	if len(tokens) != 1 {
		return
	}
	token := tokens[0]
	if str, ok := token.(pa.String); ok {
		return pr.TaggedString{S: str.Value}, true
	}
	switch keyword := getKeyword(token); keyword {
	case "none":
		return pr.TaggedString{Tag: pr.None}, true
	case "auto":
		return pr.TaggedString{Tag: pr.Auto}, true
	}
	return
}

// gopdfgo: właściwości translate, rotate i scale (CSS Transforms 2 § 5.1), w źródle nieznane.
// Wartość to jednoelementowa lista funkcji przekształcenia (pusta dla none), składana w macierz
// razem z transform (zob. pr.EffectiveTransforms). Składowe 3D (z przesunięcia i skali, obrót wokół
// dowolnej osi) zostają w wartości: całą listę składa w macierz 4×4 i spłaszcza dopiero rysowanie
// (rzut prostokątny, jak przy transform-style: flat bez perspektywy).

// translate: none | <length-percentage> [ <length-percentage> <length>? ]?
func translateProperty(tokens []Token, _ string) pr.CssProperty {
	if getSingleKeyword(tokens) == "none" {
		return pr.Transforms{}
	}
	if len(tokens) == 0 || len(tokens) > 3 {
		return nil
	}
	dims := []pr.Dimension{pr.ZeroPixels, pr.ZeroPixels}
	for i, token := range tokens {
		length := getLength(token, true, i < 2)
		if length.IsNone() {
			return nil
		}
		if i < 2 {
			dims[i] = length
		} else {
			dims = append(dims, length)
		}
	}
	return pr.Transforms{{Kind: pr.Translate, Dimensions: dims}}
}

// rotate: none | <angle> | [ x | y | z | <number>{3} ] && <angle>
func rotateProperty(tokens []Token, _ string) pr.CssProperty {
	if getSingleKeyword(tokens) == "none" {
		return pr.Transforms{}
	}
	var (
		angle    utils.Fl
		hasAngle bool
		axis     []Token
		x, y, z  = 0., 0., 1.
	)
	switch len(tokens) {
	case 1:
		angle, hasAngle = getAngle(tokens[0])
	case 2, 4:
		// kąt na początku albo na końcu
		if a, ok := getAngle(tokens[0]); ok {
			angle, hasAngle, axis = a, true, tokens[1:]
		} else if a, ok := getAngle(tokens[len(tokens)-1]); ok {
			angle, hasAngle, axis = a, true, tokens[:len(tokens)-1]
		}
	}
	if !hasAngle {
		return nil
	}
	switch len(axis) {
	case 0:
	case 1:
		switch getKeyword(axis[0]) {
		case "x":
			x, y, z = 1, 0, 0
		case "y":
			x, y, z = 0, 1, 0
		case "z":
		default:
			return nil
		}
	case 3:
		var vector [3]float64
		for i, token := range axis {
			number, ok := token.(pa.Number)
			if !ok {
				return nil
			}
			vector[i] = float64(number.ValueF)
		}
		x, y, z = vector[0], vector[1], vector[2]
	default:
		return nil
	}
	length := math.Sqrt(x*x + y*y + z*z)
	if length == 0 {
		// oś zerowa: obrót nie jest stosowany (CSS Transforms 2 § 12, rotate3d()), ale wartość nie jest none
		return pr.Transforms{{Kind: pr.Rotate, Dimensions: []pr.Dimension{pr.FToD(0)}}}
	}
	if x == 0 && y == 0 {
		// obrót w płaszczyźnie: oś (0, 0, -1) to obrót w przeciwną stronę
		return pr.Transforms{{Kind: pr.Rotate, Dimensions: []pr.Dimension{pr.FToD(utils.Fl(z/length) * angle)}}}
	}
	// obrót wokół osi w przestrzeni jak rotate3d() (CSS Transforms 2 § 12)
	return pr.Transforms{{Kind: pr.Rotate3D, Dimensions: []pr.Dimension{
		pr.FToD(utils.Fl(x)), pr.FToD(utils.Fl(y)), pr.FToD(utils.Fl(z)), pr.FToD(angle),
	}}}
}

// scale: none | [ <number> | <percentage> ]{1,3}
func scaleProperty(tokens []Token, _ string) pr.CssProperty {
	if getSingleKeyword(tokens) == "none" {
		return pr.Transforms{}
	}
	if len(tokens) == 0 || len(tokens) > 3 {
		return nil
	}
	factors := make([]pr.Dimension, len(tokens))
	for i, token := range tokens {
		var factor pr.Fl
		switch token := token.(type) {
		case pa.Number:
			factor = token.ValueF
		case pa.Percentage:
			factor = token.ValueF / 100
		case pa.FunctionBlock:
			node := parseCalcFunction(token)
			if node == nil {
				return nil
			}
			result, err := node.Resolve(func(v pr.Float, _ pr.Unit) pr.Float { return v })
			if err != nil || (!result.IsNumber && (result.Pixels != 0 || node.HasPercentage() == false)) {
				return nil
			}
			if result.IsNumber {
				factor = pr.Fl(result.Pixels.NaNToZero())
			} else {
				factor = pr.Fl(result.Percent.NaNToZero()) / 100
			}
		default:
			return nil
		}
		factors[i] = pr.FToD(factor)
	}
	if len(factors) == 1 {
		factors = append(factors, factors[0])
	}
	// skala z zostaje: skala z równa zeru daje macierz nieodwracalną i element nie jest rysowany (CSS
	// Transforms 1 § 6, test WPT individual-transform-3), co sprawdza rysowanie
	return pr.Transforms{{Kind: pr.Scale, Dimensions: factors}}
}

// gopdfgo: funkcje przekształcenia według CSS Transforms 1 § 13 i CSS Transforms 2 § 12. Źródło znało
// tylko funkcje 2D, a kąt zerowy (rotate(0deg), skew(0)) uznawało za błąd, przez co cała deklaracja
// była pomijana. Dodane: funkcje 3D (translate3d, translateZ, scale3d, scaleZ, rotate3d, rotateX,
// rotateY, rotateZ, matrix3d), <zero> w miejscu kąta, procenty w funkcjach skali oraz perspective(),
// którą przyjmujemy, ale pomijamy (rzutu perspektywicznego nie da się zapisać w PDF), z ostrzeżeniem.
// Funkcje 3D składa w macierz 4×4 i spłaszcza dopiero rysowanie (html/document, getMatrix).
func transformFunction(token Token) (pr.Transform, error) {
	name, args := pa.ParseFunction(token)
	if name == "" {
		return pr.Transform{}, ErrInvalidValue
	}
	// liczby (i procenty, gdy scaleFactors) jako argumenty funkcji
	numbers := func(args []Token, scaleFactors bool) ([]pr.Dimension, bool) {
		out := make([]pr.Dimension, len(args))
		for i, a := range args {
			switch a := a.(type) {
			case pa.Number:
				out[i] = pr.FToD(a.ValueF)
			case pa.Percentage:
				if !scaleFactors {
					return nil, false
				}
				out[i] = pr.FToD(a.ValueF / 100)
			default:
				return nil, false
			}
		}
		return out, true
	}
	angle := func(t Token) (pr.Fl, bool) {
		if n, ok := t.(pa.Number); ok && n.ValueF == 0 {
			return 0, true // <zero> w miejscu kąta (CSS Transforms 1 § 13)
		}
		return getAngle(t)
	}
	lengthPercentage := func(t Token) (pr.Dimension, bool) {
		d := getLength(t, true, true)
		return d, !d.IsNone()
	}
	length := func(t Token) (pr.Dimension, bool) {
		d := getLength(t, true, false)
		return d, !d.IsNone()
	}
	rotate3d := func(x, y, z pr.Fl, a pr.Fl) pr.Transform {
		return pr.Transform{Kind: pr.Rotate3D, Dimensions: []pr.Dimension{pr.FToD(x), pr.FToD(y), pr.FToD(z), pr.FToD(a)}}
	}
	switch len(args) {
	case 1:
		switch name {
		case "rotate", "rotatez":
			if a, ok := angle(args[0]); ok {
				return pr.Transform{Kind: pr.Rotate, Dimensions: []pr.Dimension{pr.FToD(a)}}, nil
			}
		case "rotatex":
			if a, ok := angle(args[0]); ok {
				return rotate3d(1, 0, 0, a), nil
			}
		case "rotatey":
			if a, ok := angle(args[0]); ok {
				return rotate3d(0, 1, 0, a), nil
			}
		case "skewx", "skew":
			if a, ok := angle(args[0]); ok {
				return pr.Transform{Kind: pr.Skew, Dimensions: []pr.Dimension{pr.FToD(a), pr.ZeroPixels}}, nil
			}
		case "skewy":
			if a, ok := angle(args[0]); ok {
				return pr.Transform{Kind: pr.Skew, Dimensions: []pr.Dimension{pr.ZeroPixels, pr.FToD(a)}}, nil
			}
		case "translatex", "translate":
			if l, ok := lengthPercentage(args[0]); ok {
				return pr.Transform{Kind: pr.Translate, Dimensions: []pr.Dimension{l, pr.ZeroPixels}}, nil
			}
		case "translatey":
			if l, ok := lengthPercentage(args[0]); ok {
				return pr.Transform{Kind: pr.Translate, Dimensions: []pr.Dimension{pr.ZeroPixels, l}}, nil
			}
		case "translatez":
			if l, ok := length(args[0]); ok {
				return pr.Transform{Kind: pr.Translate, Dimensions: []pr.Dimension{pr.ZeroPixels, pr.ZeroPixels, l}}, nil
			}
		case "scalex", "scaley", "scalez", "scale":
			if v, ok := numbers(args, true); ok {
				one := pr.FToD(1)
				switch name {
				case "scalex":
					return pr.Transform{Kind: pr.Scale, Dimensions: []pr.Dimension{v[0], one}}, nil
				case "scaley":
					return pr.Transform{Kind: pr.Scale, Dimensions: []pr.Dimension{one, v[0]}}, nil
				case "scalez":
					return pr.Transform{Kind: pr.Scale, Dimensions: []pr.Dimension{one, one, v[0]}}, nil
				}
				return pr.Transform{Kind: pr.Scale, Dimensions: []pr.Dimension{v[0], v[0]}}, nil
			}
		case "perspective":
			// perspective(none) to nieskończona odległość, czyli brak perspektywy
			if getKeyword(args[0]) == "none" {
				return pr.Transform{Kind: pr.Perspective}, nil
			}
			if l := getLength(args[0], false, false); !l.IsNone() {
				logger.WarningLogger.Printf("Ignored perspective in `transform: %s`, perspective projection is not supported in PDF; drawn without perspective. \n",
					pa.Serialize([]Token{token}))
				return pr.Transform{Kind: pr.Perspective}, nil
			}
		}
	case 2:
		switch name {
		case "scale":
			if v, ok := numbers(args, true); ok {
				return pr.Transform{Kind: pr.Scale, Dimensions: v}, nil
			}
		case "translate":
			x, okX := lengthPercentage(args[0])
			y, okY := lengthPercentage(args[1])
			if okX && okY {
				return pr.Transform{Kind: pr.Translate, Dimensions: []pr.Dimension{x, y}}, nil
			}
		case "skew":
			x, okX := angle(args[0])
			y, okY := angle(args[1])
			if okX && okY {
				return pr.Transform{Kind: pr.Skew, Dimensions: []pr.Dimension{pr.FToD(x), pr.FToD(y)}}, nil
			}
		}
	case 3:
		switch name {
		case "translate3d":
			x, okX := lengthPercentage(args[0])
			y, okY := lengthPercentage(args[1])
			z, okZ := length(args[2])
			if okX && okY && okZ {
				return pr.Transform{Kind: pr.Translate, Dimensions: []pr.Dimension{x, y, z}}, nil
			}
		case "scale3d":
			if v, ok := numbers(args, true); ok {
				return pr.Transform{Kind: pr.Scale, Dimensions: v}, nil
			}
		}
	case 4:
		if name == "rotate3d" {
			axis, okAxis := numbers(args[:3], false)
			a, okA := angle(args[3])
			if okAxis && okA {
				return rotate3d(pr.Fl(axis[0].Value), pr.Fl(axis[1].Value), pr.Fl(axis[2].Value), a), nil
			}
		}
	case 6:
		if name == "matrix" {
			if v, ok := numbers(args, false); ok {
				return pr.Transform{Kind: pr.Matrix, Dimensions: v}, nil
			}
		}
	case 16:
		if name == "matrix3d" {
			if v, ok := numbers(args, false); ok {
				if v[3].Value != 0 || v[7].Value != 0 || v[11].Value != 0 {
					logger.WarningLogger.Printf("Ignored perspective components of `transform: %s`, perspective projection is not supported in PDF; drawn without perspective. \n",
						pa.Serialize([]Token{token}))
				}
				return pr.Transform{Kind: pr.Matrix3D, Dimensions: v}, nil
			}
		}
	}
	return pr.Transform{}, ErrInvalidValue
}

func maxLines(tokens []Token, _ string) pr.CssProperty {
	if len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if token, ok := token.(pa.Number); ok {
		if token.IsInt() && token.Int() >= 1 { // gopdfgo: <integer [1,∞]> (CSS Overflow 4)
			return pr.TaggedInt{I: token.Int()}
		}
	}
	if keyword := getKeyword(token); keyword == "none" {
		return pr.TaggedInt{Tag: pr.None}
	}
	return nil
}

func continue_(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "discard", "-webkit-legacy": // gopdfgo: -webkit-legacy (CSS Overflow 4 § 4.2)
		return pr.String(keyword)
	default:
		return nil
	}
}

// @property()
// @single_token
// “appearance“ property validation.
func appearance(tokens []Token, _ string) pr.CssProperty {
	keyword := getSingleKeyword(tokens)
	switch keyword {
	case "auto", "none":
		return pr.String(keyword)
	default:
		return nil
	}
}
