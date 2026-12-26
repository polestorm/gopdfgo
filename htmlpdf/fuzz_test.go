package htmlpdf

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// fuzzSeeds to małe dokumenty dotykające różnych części silnika: składnia CSS, układ, podział na strony,
// SVG, obrazy.
var fuzzSeeds = []string{
	`<h1>T</h1><p>a <b>b</b> <i>c</i><br>d</p><ul><li>x<li>y</ul><ol start=-3><li>z</ol>`,
	`<style>@page{size:A5;margin:1cm;@top-center{content:counter(page) "/" counter(pages)}}h1{break-before:page}</style><h1>a</h1><h1>b</h1>`,
	`<table border=1><thead><tr><th colspan=2>a</thead><tr><td rowspan=2>b<td>c<tr><td>d<caption>e</table>`,
	`<style>table{border-collapse:collapse;width:50%}td{border:1px solid red;padding:calc(1% - 2px)}</style><table><tr><td>a<td>b</table>`,
	`<div style="display:flex;flex-wrap:wrap;gap:3px;justify-content:space-between"><p style="flex:1 0 9em">a<p style="order:-1">b</div>`,
	`<div style="display:grid;grid-template:'a b' 1fr 'a c' auto/minmax(9px,1fr) 2fr;gap:1px"><p style="grid-area:a">a<p>b<p style="grid-column:span 2">c</div>`,
	`<div style="columns:2;column-rule:1px solid"><p>a b c d e f g</p><p style="column-span:all">h</p><p>i</p></div>`,
	`<p style="float:left;width:3em;shape-outside:circle(50%)">a</p><p style="clear:both;position:relative;top:-1em">b</p><p style="position:absolute;inset:0 auto auto 5px">c</p>`,
	`<style>@counter-style s{system:cyclic;symbols:A B;suffix:""}p{counter-increment:c -1}p::before{content:counter(c,s) leader('.') target-counter('#x',page)}</style><p id=x>a`,
	`<style>div{color:red;& p{color:var(--c,blue)}@media print{&:has(p){margin:1em}}}p:nth-child(2n+1 of .a):not(#b){font:italic 700 12px/1.5 serif}</style><div><p class=a>a</div>`,
	`<p style="background:linear-gradient(45deg,red,#00f8 20%,lime),radial-gradient(circle at 10% 10%,red,transparent),conic-gradient(red,blue);border-radius:5px/9px;box-shadow:1px 1px 3px red;transform:rotate(9deg) scale(2)">a</p>`,
	`<p style="border:3px dashed;outline:2px double red;opacity:.5;filter:blur(1px);mix-blend-mode:multiply;clip-path:polygon(0 0,100% 0,50% 100%)">a</p>`,
	`<p lang=pl style="hyphens:auto;text-align:justify;width:4em;letter-spacing:1px;text-decoration:underline wavy;text-shadow:1px 1px red">niezwykłe konstantynopolitańczykowianeczka</p>`,
	`<p dir=rtl>שלום abc <bdo dir=ltr>עולם</bdo></p><p style="white-space:pre-wrap;tab-size:3;word-break:break-all">a	b  c</p>`,
	`<style>a::after{content:" (" attr(href) ")"}@supports (display:grid){a{float:footnote}}</style><a href="#q">a</a><a id=q href="http://x/">b</a>`,
	`<svg width=90 height=90 viewBox="0 0 9 9" preserveAspectRatio="xMidYMid slice"><defs><linearGradient id=g><stop offset=0 stop-color=red /><stop offset=1 stop-opacity=.3 /></linearGradient><clipPath id=c clipPathUnits=objectBoundingBox><rect width=.5 height=1 /></clipPath></defs><path d="M1,1h5v5a2 1 30 0 1-3-2q1 1 2 2t3 1z" fill="url(#g)" clip-path="url(#c)" stroke="url(#g)"/></svg>`,
	`<svg width=90 height=90><defs><pattern id=p width=5 height=5 patternUnits=userSpaceOnUse><circle r=2 /></pattern><marker id=m orient=auto><path d="M0 0L1 1"/></marker><mask id=k><rect width=9 height=9 fill=#fff /></mask><filter id=f><feOffset dx=1 /><feBlend/></filter></defs><polyline points="1,1 5,9 9,1" marker-mid="url(#m)" stroke-dasharray="1 2" fill="url(#p)" mask="url(#k)"/><text x="1 2" y=5 rotate="9 5" textLength=30 filter="url(#f)">a<tspan dx=1>b</tspan></text><use href="#m"/></svg>`,
	`<img src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 1 1'%3E%3Crect width='1' height='1'/%3E%3C/svg%3E" style="width:9px;object-fit:cover">`,
	`<img alt=x src="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==">`,
	`<form><input value=a><input type=checkbox checked><select><option>a<option selected>b</select><textarea>c</textarea><button>d</button></form>`,
	`<div style="height:3000px;border:1px solid"><p style="break-inside:avoid;margin-top:900px">a</p><p style="orphans:3;widows:3">b<br>c<br>d</p></div>`,
	`<math><mfrac><mi>a</mi><msqrt><mi>b</mi></msqrt></mfrac></math><ruby>a<rt>b</ruby><details open><summary>a</summary>b</details>`,
}

// tooExpensive odrzuca liczby od sześciu cyfr i wykładniki: „height: 9999999px” to poprawny dokument na
// tysiące stron, który tylko zatrzymuje fuzzer.
var tooExpensive = regexp.MustCompile(`[0-9]{6}|[0-9][eE][+]?[0-9]`)

// fuzzTimeout: dokument do 4 KiB renderuje się w milisekundach, więc przekroczenie to zapętlenie albo
// koszt niewspółmierny do rozmiaru. Zapas jest na obciążoną stację i instrumentację pokrycia. Dwa renderowania
// muszą zmieścić się w 10 s: po tym czasie Go zabija proces roboczy, a gdy dzieje się to podczas skracania
// wejścia, nie zgłasza błędu i gubi wejście.
const fuzzTimeout = 3 * time.Second

// FuzzRender: dowolny HTML, CSS i SVG daje PDF bez paniki silnika, w rozsądnym czasie, a drugie renderowanie
// te same bajty. Ziarna to też małe pliki z testdata.
func FuzzRender(f *testing.F) {
	var opts Options
	for _, name := range []string{"tinos/Tinos-Regular.ttf", "tinos/Tinos-Bold.ttf", "arimo/Arimo-Regular.ttf"} {
		data, err := os.ReadFile(filepath.Join("../testdata/fonts", name))
		if err != nil {
			f.Fatal(err)
		}
		opts.Fonts = append(opts.Fonts, Font{Name: filepath.Base(name), Data: data})
	}
	opts.GenericFamilies = map[string][]string{"serif": {"Tinos"}, "sans-serif": {"Arimo"}}
	opts.FontCache = NewFontCache(0)

	for _, s := range fuzzSeeds {
		f.Add([]byte(s), byte(0))
	}
	files := []string{}
	for _, pattern := range []string{"wpt/*/*.html", "wpt/*/*/*.html", "wpt/*/*/*/*.html", "wpt/*/*/*/*/*.html", "svg/*.svg"} {
		found, _ := filepath.Glob(filepath.Join("../testdata", pattern))
		files = append(files, found...)
	}
	for i, file := range files {
		if data, err := os.ReadFile(file); err == nil && len(data) <= maxFuzzInput {
			f.Add(data, byte(i))
		}
	}

	f.Fuzz(func(t *testing.T, html []byte, mode byte) {
		if len(html) > maxFuzzInput || tooExpensive.Match(html) {
			return
		}
		opts := opts
		opts.Tagged = mode&1 != 0
		opts.Continuous = mode&2 != 0
		opts.ExactLengths = mode&4 != 0
		render := func() []byte {
			ctx, cancel := context.WithTimeout(context.Background(), fuzzTimeout)
			defer cancel()
			result, err := Render(ctx, html, opts)
			if errors.Is(err, ErrEngine) || errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			return result.PDF
		}
		if a, b := render(), render(); !bytes.Equal(a, b) {
			t.Fatal("dwa renderowania dały różne bajty")
		}
	})
}

const maxFuzzInput = 4 << 10
