package svg

import (
	"strconv"
	"strings"

	"github.com/polestorm/gopdfgo/internal/webrender/logger"
)

// attributeCheck sprawdza, czy wartość atrybutu da się odczytać.
type attributeCheck func(string) error

func checkValue(s string) error     { _, err := parseValue(s); return err }
func checkValues(s string) error    { _, err := parseValues(s); return err }
func checkOpacity(s string) error   { _, err := parseOpacity(s); return err }
func checkTransform(s string) error { _, err := parseTransform(s); return err }
func checkPainter(s string) error   { _, err := newPainter(s); return err }
func checkNumber(s string) error    { _, err := strconv.ParseFloat(strings.TrimSpace(s), 32); return err }
func checkOrientation(s string) error {
	_, err := parseOrientation(s)
	return err
}

// attributeChecks: atrybuty, których błędna wartość kończyła odczyt całego obrazu.
var attributeChecks = map[string]attributeCheck{
	"x": checkValue, "y": checkValue, "width": checkValue, "height": checkValue,
	"cx": checkValue, "cy": checkValue, "r": checkValue, "rx": checkValue, "ry": checkValue,
	"fx": checkValue, "fy": checkValue, "fr": checkValue,
	"x1": checkValue, "y1": checkValue, "x2": checkValue, "y2": checkValue,
	"refX": checkValue, "refY": checkValue, "markerWidth": checkValue, "markerHeight": checkValue,
	"offset": checkValue, "startOffset": checkValue, "textLength": checkValue, "letter-spacing": checkValue,
	"font-size": checkValue, "stroke-width": checkValue, "stroke-dashoffset": checkValue,
	"stroke-dasharray": checkValues, "dx": checkValues, "dy": checkValues,
	"opacity": checkOpacity, "stroke-opacity": checkOpacity, "fill-opacity": checkOpacity,
	"stop-opacity": checkOpacity, "flood-opacity": checkOpacity,
	"transform": checkTransform, "gradientTransform": checkTransform, "patternTransform": checkTransform,
	"fill": checkPainter, "stroke": checkPainter,
	"stroke-miterlimit": checkNumber, "orient": checkOrientation,
}

// dropInvalid usuwa z elementu tag atrybuty, których wartości nie da się odczytać: działają wtedy jak
// nieobecne, czyli właściwość jest dziedziczona albo ma wartość początkową (SVG 2 § 6.6 i § 2, obsługa
// błędów). Źródło odrzucało z ich powodu cały obraz. Wartości z var() i słowa kluczowe CSS rozwiązuje
// dalsza część kaskady; withVars mówi, że element ma wartości z var().
func (na nodeAttributes) dropInvalid(tag string) (withVars bool) {
	for key, value := range na {
		check := attributeChecks[key]
		if (key == "x" || key == "y") && isTextContentTag(tag) {
			check = checkValues // listy położeń znaków
		}
		if strings.HasPrefix(tag, "fe") && (key == "rx" || key == "dx" || key == "dy") {
			continue
		}
		if check == nil || value == "" || value == "inherit" {
			continue
		}
		if strings.Contains(value, "var(") {
			withVars = true
			continue
		}
		if check(value) != nil {
			logger.WarningLogger.Printf("SVG: invalid value %q of attribute %s on <%s> ignored", value, key, tag)
			delete(na, key)
		}
	}
	return withVars
}
