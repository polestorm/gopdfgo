package svg

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/utils"
)

// provide low-level functions to read basic SVG data

type Fl = utils.Fl

// Unit is an enum type for units supported in SVG images.
type Unit uint8

// Units supported.
const (
	_ Unit = iota
	Px
	Cm
	Mm
	Pt
	In
	Q
	Pc

	// Special case : percentage (%) relative to the viewbox
	Perc
	// Special case : relative to the font size
	Em
	Rem
	// Special case : relative to the font size
	Ex

	// special values for internal use
	auto
	autoStartReverse
)

var units = [...]string{Px: "px", Cm: "cm", Mm: "mm", Pt: "pt", In: "in", Q: "Q", Pc: "pc", Perc: "%", Em: "em", Rem: "rem", Ex: "ex"}

func (u Unit) String() string {
	if int(u) < len(units) {
		return units[u]
	}
	return fmt.Sprintf("<unit %d>", u)
}

var toPx = [...]Fl{
	Px: 1, Cm: 96. / 2.54, Mm: 9.6 / 2.54, Pt: 96. / 72., In: 96., Q: 96. / 40. / 2.54, Pc: 96. / 6.,
	// other units depend on context
}

// 12pt
const defaultFontSize Fl = 96 * 12 / 72

// Value is a Value expressed in a unit.
// It may be relative, meaning that context is needed
// to obtain the actual Value (see the `resolve` method)
type Value struct {
	V Fl
	U Unit
}

// look for an absolute unit, or nothing (considered as pixels)
// % is also supported.
// it returns an empty value when 's' is empty
func parseValue(s string) (Value, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Value{}, nil
	}

	resolvedUnit := Px
	for u, suffix := range units {
		if u == 0 {
			continue
		}
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
			resolvedUnit = Unit(u)
			break
		}
	}
	v, err := strconv.ParseFloat(s, 32)
	return Value{U: resolvedUnit, V: Fl(v)}, err
}

// Resolve convert `v` to pixels, resolving percentage and
// units relative to the font size.
func (v Value) Resolve(fontSize, percentageReference Fl) Fl {
	switch v.U {
	case Px, 0: // fast path for a common case
		return v.V
	case Perc:
		return v.V * percentageReference / 100
	case Em, Rem:
		return v.V * fontSize
	case Ex: // assume that 1em == 2ex
		return v.V * fontSize / 2
	default: // use the convertion table
		return v.V * toPx[v.U]
	}
}

// returns the index of the end of the first number starting at pos
// it is assumed that data[pos] is not a whitespace
// if isFlag is true only "0" or "1" are allowed,
// meaning for instance that 12 is parsed are 1 2, not 12.
func consumeNumber(data []byte, pos int, isFlag bool) int {
	if isFlag {
		return pos + 1
	}
	start := data[pos]
	seenDot := start == '.'
	pos++
	for ; pos < len(data); pos++ {
		c := data[pos]
		switch c {
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			continue
		case '.':
			if seenDot { // .5.5 is interpreted as 0.5 0.5
				return pos
			}
			// else continue: floating point
			seenDot = true
		case '-', '+':
			// new number, expected on exponents
			if data[pos-1] == 'e' || data[pos-1] == 'E' {
				continue
			}
			return pos
		default:
			// accept numbers and exponents
			if c == 'e' || c == 'E' {
				continue
			}
			return pos
		}
	}
	return pos
}

// parsePoints reads a set of floating point values from the SVG format number string.
// units are not supported.
// to reduce allocations, values are appended to `points`, which is supposed to have 0 length,
// and is returned
// isEllipticalArc should be true for 'A' and 'a' commands, and is required
// to handle special case in number parsing
func parsePoints(dataPoints string, points []Fl, isEllipticalArc bool) ([]Fl, error) {
	data := []byte(dataPoints)
	for pos := 0; pos < len(data); {
		c := data[pos]
		if '0' <= c && c <= '9' || c == '.' || c == '-' || c == 'e' || c == 'E' {
			// for elliptical arc, arguments 4 and 5 are flags
			// modulo the number of parameters in an elliptical arc command
			isFlag := isEllipticalArc && (len(points)%7 == 3 || len(points)%7 == 4)

			endNumber := consumeNumber(data, pos, isFlag)
			value, err := strconv.ParseFloat(dataPoints[pos:endNumber], 32)
			if err != nil {
				return nil, err
			}
			points = append(points, Fl(value))
			pos = endNumber
		} else {
			pos++ // skip "whitespaces"
		}
	}
	return points, nil
}

// parseValues reads a list of whitespace or comma-separated list of value,
// with units.
// the empty string or "none" are matched to a nil slice
func parseValues(dataPoints string) (points []Value, err error) {
	if dataPoints == "" || dataPoints == "none" {
		return nil, nil
	}

	fields := strings.FieldsFunc(dataPoints, func(r rune) bool { return r == ' ' || r == ',' })
	points = make([]Value, len(fields))
	for i, v := range fields {
		val, err := parseValue(v)
		if err != nil {
			return nil, err
		}
		points[i] = val
	}
	return points, nil
}

// parses opacity, stroke-opacity, fill-opacity attributes,
// returning 1 as a default value
func parseOpacity(value string) (Fl, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 1, nil
	}
	ratio := 1.
	if strings.HasSuffix(value, "%") {
		ratio = 100
		value = strings.TrimSpace(value[:len(value)-1])
	}
	out, err := strconv.ParseFloat(value, 32)
	return Fl(out / ratio), err
}

// if the URL is invalid, the empty string is returned
func parseURLFragment(url_ string) string {
	u, err := parseURL(url_)
	if err != nil {
		return ""
	}
	return u.Fragment
}

// parse a URL, possibly in a "url(…)" string.
func parseURL(url_ string) (*url.URL, error) {
	if strings.HasPrefix(url_, "url(") && strings.HasSuffix(url_, ")") {
		url_ = url_[4 : len(url_)-1]
		if len(url_) >= 2 {
			if (url_[0] == '"' && url_[len(url_)-1] == '"') || (url_[0] == '\'' && url_[len(url_)-1] == '\'') {
				url_ = url_[1 : len(url_)-1]
			}
		}
	}
	return url.Parse(url_)
}

func parseViewbox(attr string) (Rectangle, error) {
	points, err := parsePoints(attr, nil, false)
	if err != nil {
		return Rectangle{}, err
	}
	if len(points) != 4 {
		return Rectangle{}, fmt.Errorf("expected 4 numbers for viewbox, got %s", attr)
	}
	return Rectangle{points[0], points[1], points[2], points[3]}, nil
}

// return an empty list for empty attributes
func parseTransform(attr string) (out []transform, err error) {
	// gopdfgo: transform: none (właściwość CSS) to pusta lista przekształceń (CSS Transforms 1 § 6)
	if strings.TrimSpace(attr) == "none" {
		return nil, nil
	}
	ts := strings.Split(attr, ")")
	for _, t := range ts {
		t = strings.TrimSpace(t)
		if len(t) == 0 {
			continue
		}

		d := strings.Split(t, "(")
		if len(d) != 2 || d[1] == "" {
			return nil, fmt.Errorf("invalid transformation: %s", t) // badly formed transformation
		}
		transformKind := strings.ToLower(strings.TrimSpace(d[0]))
		// gopdfgo: funkcje przekształceń CSS (CSS Transforms 1 § 13): kąty z jednostką (deg, grad, rad,
		// turn) w rotate i skew oraz funkcje jednoosiowe translateX/Y, scaleX/Y, rotateZ; atrybut
		// transform SVG to ta sama właściwość (§ 12), a źródło znało tylko składnię SVG 1.1, więc np.
		// „rotate(45deg)” z arkusza unieważniało cały element
		var points []Value
		switch transformKind {
		case "rotate", "rotatez", "skew", "skewx", "skewy":
			points, err = parseAngleValues(d[1])
		default:
			points, err = parseValues(d[1])
		}
		if err != nil {
			return nil, fmt.Errorf("invalid transform: %s", err)
		}
		switch L := len(points); {
		case transformKind == "rotatez" && L == 1:
			transformKind = "rotate"
		case transformKind == "translatex" && L == 1:
			transformKind = "translate"
		case transformKind == "translatey" && L == 1:
			points = []Value{{0, Px}, points[0]}
			transformKind = "translate"
		case transformKind == "scalex" && L == 1:
			points = []Value{points[0], {1, Px}}
			transformKind = "scale"
		case transformKind == "scaley" && L == 1:
			points = []Value{{1, Px}, points[0]}
			transformKind = "scale"
		}
		L := len(points)
		var tr transform
		copy(tr.args[:], points)

		switch transformKind {
		case "rotate":
			if L == 1 {
				tr.kind = rotate
			} else if L == 3 {
				tr.kind = rotateWithOrigin
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "translate":
			if L == 1 {
				tr.args[1] = Value{0, Px}
				tr.kind = translate
			} else if L == 2 {
				tr.kind = translate
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "skew":
			if L == 2 {
				tr.kind = skew
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "skewx":
			if L == 1 {
				tr.kind = skew
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "skewy":
			if L == 1 {
				tr.kind = skew
				tr.args[1] = tr.args[0]
				tr.args[0] = Value{0, Px}
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "scale":
			if L == 1 {
				tr.args[1] = tr.args[0]
				tr.kind = scale
			} else if L == 2 {
				tr.kind = scale
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		case "matrix":
			if L == 6 {
				tr.kind = customMatrix
			} else {
				return nil, fmt.Errorf("invalid transformation: %s", t)
			}
		default:
			return nil, fmt.Errorf("invalid transformation: %s", t)
		}

		out = append(out, tr)

	}

	return out, nil
}

// parseRotateProperty (gopdfgo) czyta właściwość rotate (CSS Transforms 2 § 5.1) w postaci
// „<angle>”, „z <angle>” albo „0 0 <z> <angle>” z z > 0 (z < 0 odwraca kierunek).
func parseRotateProperty(s string) (transform, bool) {
	fields := strings.Fields(strings.ToLower(s))
	if len(fields) == 0 {
		return transform{}, false
	}
	angleText := fields[len(fields)-1]
	if !strings.HasSuffix(angleText, "deg") && !strings.HasSuffix(angleText, "rad") && !strings.HasSuffix(angleText, "turn") {
		return transform{}, false // także grad: kończy się na „rad”
	}
	angle, err := parseAngle(angleText)
	if err != nil {
		return transform{}, false
	}
	switch axis := fields[:len(fields)-1]; len(axis) {
	case 0:
	case 1:
		if axis[0] != "z" {
			return transform{}, false
		}
	case 3:
		x, errX := strconv.ParseFloat(axis[0], 64)
		y, errY := strconv.ParseFloat(axis[1], 64)
		z, errZ := strconv.ParseFloat(axis[2], 64)
		if errX != nil || errY != nil || errZ != nil || x != 0 || y != 0 || z == 0 {
			return transform{}, false
		}
		if z < 0 {
			angle.V = -angle.V
		}
	default:
		return transform{}, false
	}
	return transform{kind: rotate, args: [6]Value{angle}}, true
}

// parseAngle (gopdfgo) czyta kąt w stopniach: liczbę bez jednostki (składnia SVG) albo <angle> CSS
// z jednostką deg, grad, rad lub turn (CSS Values 4 § 7.1). Wartość bez jednostki kąta czyta
// parseValue (zachowanie źródła).
func parseAngle(s string) (Value, error) {
	s = strings.TrimSpace(s)
	for _, u := range [...]struct {
		suffix string
		factor float64
	}{{"deg", 1}, {"grad", 0.9}, {"rad", 180 / math.Pi}, {"turn", 360}} {
		if strings.HasSuffix(s, u.suffix) {
			f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, u.suffix)), 64)
			return Value{Fl(f * u.factor), Px}, err
		}
	}
	return parseValue(s)
}

// parseAngleValues (gopdfgo): jak parseValues, z kątami według parseAngle.
func parseAngleValues(data string) ([]Value, error) {
	fields := strings.FieldsFunc(data, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' })
	out := make([]Value, len(fields))
	for i, f := range fields {
		v, err := parseAngle(f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// individualTransforms czyta właściwości translate, rotate i scale (CSS Transforms 2 § 5.1), w tej
// kolejności. Procenty translate liczone są względem pola odniesienia (transform-box, zob.
// nodeTransform), składowa z jest pomijana, a wartość niepoprawna ignorowana. rotate czytamy tylko
// z kątem z jednostką (<angle>, ewentualnie z osią z albo 0 0 1), bo atrybut rotate elementu text
// to lista liczb o innym znaczeniu (obrót znaków); obrót wokół innych osi pomijamy (rysunek 2D).
func (na nodeAttributes) individualTransforms() (out []transform) {
	if values, err := parseValues(na["translate"]); err == nil && len(values) >= 1 && len(values) <= 3 {
		tr := transform{kind: translate}
		tr.args[0] = values[0]
		tr.args[1] = Value{0, Px}
		if len(values) >= 2 {
			tr.args[1] = values[1]
		}
		out = append(out, tr)
	}
	if tr, ok := parseRotateProperty(na["rotate"]); ok {
		out = append(out, tr)
	}
	if values, err := parseValues(na["scale"]); err == nil && len(values) >= 1 && len(values) <= 3 {
		tr := transform{kind: scale}
		for i, v := range values {
			if v.U == Perc {
				values[i] = Value{v.V / 100, Px}
			}
		}
		tr.args[0], tr.args[1] = values[0], values[0]
		if len(values) >= 2 {
			tr.args[1] = values[1]
		}
		if len(values) == 3 && values[2].V == 0 {
			tr.args[0], tr.args[1] = Value{0, Px}, Value{0, Px} // macierz nieodwracalna: element nie jest rysowany
		}
		out = append(out, tr)
	}
	return out
}

type preserveAspectRatio struct {
	xPosition, yPosition string
	none                 bool // align == "none"
	slice                bool // meet or slice
}

func parsePreserveAspectRatio(s string) (out preserveAspectRatio) {
	out.xPosition, out.yPosition = "min", "min"
	aspectRatio := strings.Split(s, " ")
	align := aspectRatio[0]
	if align != "none" || len(align) >= 5 {
		out.xPosition = strings.ToLower(align[1:4])
		out.yPosition = strings.ToLower(align[5:])
	}
	out.none = align == "none"
	out.slice = len(aspectRatio) >= 2 && aspectRatio[1] == "slice"
	return out
}

// accepts angle or "auto" or "auto-start-reverse"
// the angle is expressed in degrees
// the empty is matched to a 0 angle
func parseOrientation(attr string) (Value, error) {
	attr = strings.TrimSpace(attr)
	switch attr {
	case "":
		return Value{}, nil
	case "auto":
		return Value{U: auto}, nil
	case "auto-start-reverse":
		return Value{U: autoStartReverse}, nil
	default:
		// gopdfgo: orient przyjmuje <angle> z jednostką (SVG 2 § 13.7.2); źródło znało tylko liczbę
		factor := 1.
		for _, u := range [...]struct {
			suffix string
			factor float64
		}{{"deg", 1}, {"grad", 0.9}, {"rad", 180 / math.Pi}, {"turn", 360}} {
			if strings.HasSuffix(attr, u.suffix) {
				attr, factor = strings.TrimSuffix(attr, u.suffix), u.factor
				break
			}
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(attr), 32)
		return Value{V: Fl(f * factor)}, err
	}
}

// default to 400 if invalid
func parseFontWeight(s string) int {
	switch s {
	case "normal":
		return 400
	case "bold":
		return 700
	default:
		v, err := strconv.Atoi(s)
		if err != nil {
			return 400
		}
		return v
	}
}

type anchor uint8

const (
	start anchor = iota + 1
	middle
	end
	top
	bottom
)

// default to 0 when invalid
func parseAnchor(s string) anchor {
	switch s {
	case "start":
		return start
	case "middle":
		return middle
	case "end":
		return end
	case "top":
		return top
	case "bottom":
		return bottom
	default:
		return 0
	}
}

type baseline uint8

const (
	central baseline = iota + 1
	ascent
	descent
)

// default to 0 when invalid
func parseBaseline(s string) baseline {
	switch s {
	case "central", "middle":
		return central
	case "text-before-edge", "before_edge", "top", "hanging", "text-top":
		return ascent
	case "text-after-edge", "after_edge", "bottom", "text-bottom":
		return descent
	default:
		return 0
	}
}
