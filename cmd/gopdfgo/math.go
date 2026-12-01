//go:build !nomath

package main

import (
	"sync"

	"github.com/polestorm/gomathgo/fonts/stixtwo"
	"github.com/polestorm/gomathgo/mathsvg"
	"github.com/polestorm/gopdfgo/htmlpdf"
)

// mathFont: czcionka STIX Two Math parsowana przy pierwszym wzorze, więc dokument bez wzorów nic nie płaci.
var mathFont = sync.OnceValues(func() (*mathsvg.Font, error) { return mathsvg.ParseFont(stixtwo.Data()) })

// typesetMath składa wzory MathML przez gomathgo (ADR 0057); znacznik kompilacji nomath usuwa adapter
// i zależność od gomathgo z polecenia.
func typesetMath(m htmlpdf.Math) ([]byte, error) {
	font, err := mathFont()
	if err != nil {
		return nil, err
	}
	img, err := mathsvg.FromMathML(m.MathML, font)
	if err != nil {
		return nil, err
	}
	return img.SVG, nil
}

var mathFunc htmlpdf.MathFunc = typesetMath
