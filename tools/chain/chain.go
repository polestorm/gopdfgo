package chain

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"regexp"
	"sync"

	"github.com/polestorm/godocxgo/docx"
	"github.com/polestorm/godocxgo/mdwriter"
	"github.com/polestorm/gomathgo/fonts/stixtwo"
	"github.com/polestorm/gomathgo/formula"
	"github.com/polestorm/gomathgo/mathsvg"
	"github.com/polestorm/gomdgo/markdown"
	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Output: wynik każdego ogniwa łańcucha.
type Output struct {
	Markdown []byte
	HTML     []byte
	PDF      []byte
	// Formulas: wzory, które gomdgo oddał funkcji Config.Math.
	Formulas int
	// LaTeX: zapis każdego wzoru w kolejności dokumentu.
	LaTeX    []string
	Warnings []string
}

// pageCSS: odstęp wokół wzoru blokowego. Markdown nie niesie odstępów akapitów z DOCX, a MathML Core nie daje
// wzorowi blokowemu marginesu, więc daje go strona (ADR 0060).
const pageCSS = `math[display=block]{margin:.6em 0}`

var mathFont = sync.OnceValues(func() (*mathsvg.Font, error) { return mathsvg.ParseFont(stixtwo.Data()) })

// typeset: adapter gomathgo dla gopdfgo, ten sam co w poleceniu gopdfgo (cmd/gopdfgo/math.go).
func typeset(m htmlpdf.Math) ([]byte, error) {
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

// Run przeprowadza plik DOCX przez cały łańcuch; plik bez wzorów kończy się na Markdown (bez HTML i PDF).
// Wzór, którego gomathgo nie przyjmie, przerywa pracę (tak jak w poleceniu gomdgo-full); opts to ustawienia
// gopdfgo bez funkcji wzorów.
func Run(ctx context.Context, data []byte, opts htmlpdf.Options) (Output, error) {
	var out Output
	doc, _, err := docx.Read(bytes.NewReader(data), int64(len(data)), docx.Options{})
	if err != nil {
		return out, fmt.Errorf("godocxgo: %w", err)
	}
	out.Markdown, _ = mdwriter.Write(doc, mdwriter.Options{})

	conv := markdown.New(markdown.Config{Math: func(m markdown.Math) ([]byte, error) {
		out.Formulas++
		out.LaTeX = append(out.LaTeX, m.Source)
		return formula.MathML(m.Source, formula.Options{Display: m.Display})
	}})
	body, err := conv.Render(out.Markdown)
	if err != nil {
		return out, fmt.Errorf("gomdgo: %w", err)
	}
	if out.Formulas == 0 {
		return out, nil // bez wzorów łańcuch nie ma czego sprawdzać w PDF
	}
	out.HTML = append([]byte(`<!DOCTYPE html><html lang="pl"><head><meta charset="utf-8"><title>Łańcuch wzorów</title>`+
		`<style>`+pageCSS+`</style></head><body>`), body...)
	out.HTML = append(out.HTML, "</body></html>"...)

	opts.Math = typeset
	res, err := htmlpdf.Render(ctx, out.HTML, opts)
	if err != nil {
		return out, fmt.Errorf("gopdfgo: %w", err)
	}
	out.PDF = res.PDF
	for _, w := range res.Warnings {
		out.Warnings = append(out.Warnings, w.Message)
	}
	return out, nil
}

var (
	streamStart = regexp.MustCompile(`stream\r?\n`)
	formulaTag  = regexp.MustCompile(`/S\s*/Formula\b`)
	mathMLName  = regexp.MustCompile(`formula-\d+\.mml`)
)

// Inventory: co PDF niesie o wzorach.
type Inventory struct {
	// Formulas: elementy struktury Formula.
	Formulas int
	// ActualText: zakresy treści oznaczone /ActualText (tekst wzoru do kopiowania).
	ActualText int
	// MathMLFiles: różne pliki MathML przypięte przez /AF.
	MathMLFiles int
}

// Count przegląda PDF razem z rozpakowanymi strumieniami (struktura może leżeć w strumieniach obiektów).
func Count(pdf []byte) Inventory {
	all := [][]byte{pdf}
	for _, loc := range streamStart.FindAllIndex(pdf, -1) {
		r, err := zlib.NewReader(bytes.NewReader(pdf[loc[1]:]))
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(r)
		all = append(all, data)
	}
	joined := bytes.Join(all, nil)
	names := map[string]bool{}
	for _, n := range mathMLName.FindAll(joined, -1) {
		names[string(n)] = true
	}
	return Inventory{
		Formulas:    len(formulaTag.FindAll(joined, -1)),
		ActualText:  bytes.Count(joined, []byte("/ActualText")),
		MathMLFiles: len(names),
	}
}
