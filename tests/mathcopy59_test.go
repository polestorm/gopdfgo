package tests

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Wzór do kopiowania i wyszukiwania (ADR 0059): złożony wzór leży w treści oznaczonej /Span z /ActualText
// równym zapisowi liniowemu UnicodeMath, a pod rysunkiem stoją niewidoczne znaki (tryb 3) z tym samym
// tekstem w ToUnicode, na linii bazowej wiersza.

const copyPage = `<!DOCTYPE html><body style="font-family:'Noto Sans'"><p>One <math><mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup></math> two <math><mfrac><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><mi>γ</mi></mfrac></math> end</p>`

func TestMathCopyText(t *testing.T) {
	for _, tagged := range []bool{false, true} {
		ctx := context.Background()
		result, err := htmlpdf.Render(ctx, []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Tagged: tagged})
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.TrimSpace(string(extractText(t, result.PDF))); text != "One E=mc^2 two (a+b)/γ end" {
			t.Errorf("tagged=%v: tekst %q", tagged, text)
		}
		again, err := htmlpdf.Render(ctx, []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Tagged: tagged})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(result.PDF, again.PDF) {
			t.Errorf("tagged=%v: dwa renderowania dają różne bajty", tagged)
		}
	}
}

// Strumień treści: /ActualText w napisie tekstowym PDF (ASCII albo UTF-16BE), niewidoczne znaki w trybie 3,
// po jednym na znak zapisu.
func TestMathCopyContentStream(t *testing.T) {
	result, err := htmlpdf.Render(context.Background(), []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Uncompressed: true})
	if err != nil {
		t.Fatal(err)
	}
	pdf := string(result.PDF)
	for _, want := range []string{"/ActualText\n(E=mc^2)\n>> BDC", "/ActualText\n(\xfe\xff\x00\\(\x00a\x00+\x00b\x00\\)\x00/\x03\xb3)\n>> BDC", "/Subtype/Type3"} {
		if !strings.Contains(pdf, want) {
			t.Errorf("brak %q", want)
		}
	}
	if n := len(regexp.MustCompile(`3 Tr`).FindAllString(pdf, -1)); n != 2 {
		t.Errorf("tryb 3 (niewidoczny tekst) %d razy, oczekiwane 2", n)
	}
	if !regexp.MustCompile(`\(\x01\x02\x03\x04\x05\x06\)Tj`).MatchString(pdf) {
		t.Error("brak sześciu niewidocznych znaków dla E=mc^2")
	}
}

// Bez funkcji wzór jest tekstem elementów i nie dostaje ani /ActualText, ani warstwy niewidocznej.
func TestMathCopyWithoutFunction(t *testing.T) {
	result, err := htmlpdf.Render(context.Background(), []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Uncompressed: true})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(result.PDF, []byte("/ActualText")) || bytes.Contains(result.PDF, []byte("/Type3")) {
		t.Error("wzór bez funkcji ma /ActualText albo czcionkę Type 3")
	}
}
