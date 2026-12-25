package pdf

import (
	"strings"

	cs "github.com/polestorm/gopdfgo/internal/pdflib/contentstream"
	"github.com/polestorm/gopdfgo/internal/pdflib/model"
	"github.com/polestorm/gopdfgo/internal/webrender/backend"
	"github.com/polestorm/gopdfgo/internal/webrender/css/parser"
	"github.com/polestorm/gopdfgo/internal/webrender/logger"
	"github.com/polestorm/gopdfgo/internal/webrender/matrix"
	"github.com/polestorm/gopdfgo/internal/webrender/utils"
)

type fl = utils.Fl

var (
	_ backend.Canvas       = (*group)(nil)
	_ backend.Page         = (*outputPage)(nil)
	_ backend.GraphicState = (*group)(nil)
)

func (g *group) SetAlphaMask(mask backend.Canvas) {
	alphaStream := mask.(*group).stream
	g.drawMask(&alphaStream)
}

func (g *group) SetColorPattern(p backend.Canvas, contentWidth, contentHeight fl, mt matrix.Transform, stroke bool) {
	mat := model.Matrix{mt.A, mt.B, mt.C, mt.D, mt.E, mt.F}
	mat = mat.Multiply(g.stream.State.Matrix)

	// initiate the pattern ...
	_, _, gridWidth, gridHeight := p.GetBoundingBox()
	pattern := &model.PatternTiling{
		XStep: gridWidth, YStep: gridHeight,
		Matrix:     mat,
		PaintType:  1,
		TilingType: 1,
	}

	contentXObject := p.(*group).stream.ToXFormObject(compressStreams)
	// wrap the content into a Do command
	patternApp := cs.NewGraphicStream(model.Rectangle{Llx: 0, Lly: 0, Urx: contentWidth, Ury: contentHeight})
	patternApp.AddXObject(contentXObject)
	patternApp.ApplyToTilling(pattern)

	// select the color space
	patternName := g.stream.AddPattern(pattern)
	if stroke {
		g.stream.Ops(cs.OpSetStrokeColorSpace{ColorSpace: model.ColorSpacePattern})
		g.stream.Ops(cs.OpSetStrokeColorN{Pattern: patternName})
	} else {
		g.stream.Ops(cs.OpSetFillColorSpace{ColorSpace: model.ColorSpacePattern})
		g.stream.Ops(cs.OpSetFillColorN{Pattern: patternName})
	}
	// gopdfgo: wzorzec niesie własną przezroczystość, więc stała alfa wypełnienia (ca) albo obrysu (CA)
	// wraca do 1. W źródle zostawała alfa poprzedniego koloru, np. półprzezroczystego obramowania
	// sąsiedniego pudełka, i obraz tła był malowany wyblakły (CSS Backgrounds 3 § 3.1: obraz tła
	// rysujemy z jego własną przezroczystością; testy WPT background-origin/*).
	if stroke {
		g.stream.SetStrokeAlpha(1)
	} else {
		g.stream.SetFillAlpha(1)
	}
}

func (g *group) SetBlendingMode(mode string) {
	// PDF blend modes have TitleCase
	chunks := strings.Split(mode, "-")
	for i, s := range chunks {
		chunks[i] = strings.Title(s)
	}
	bm := strings.Join(chunks, "")
	g.stream.SetGraphicState(&model.GraphicState{BM: []model.Name{model.ObjName(bm)}})
}

func (g *group) Clip(evenOdd bool) {
	g.paintPath(false) // gopdfgo: ścieżka przycinająca nie jest treścią (zob. tagged.go)
	if evenOdd {
		g.stream.Ops(cs.OpEOClip{}, cs.OpEndPath{})
	} else {
		g.stream.Ops(cs.OpClip{}, cs.OpEndPath{})
	}
}

func (g *group) SetAlpha(alpha fl, stroke bool) {
	if stroke {
		g.stream.SetStrokeAlpha(alpha)
	} else {
		g.stream.SetFillAlpha(alpha)
	}
}

func (g *group) SetColorRgba(color parser.RGBA, stroke bool) {
	alpha := color.A
	color.A = 1 // do not take into account the opacity, it is handled by `setXXXAlpha`
	if stroke {
		g.stream.SetColorStroke(color)
		g.stream.SetStrokeAlpha(alpha)
	} else {
		g.stream.SetColorFill(color)
		g.stream.SetFillAlpha(alpha)
	}
}

func (g *group) SetLineWidth(width fl) {
	g.cull.lineWidth = width // gopdfgo: zob. cull.go
	g.stream.Ops(cs.OpSetLineWidth{W: width})
}

func (g *group) SetDash(dashes []fl, offset fl) {
	g.stream.Ops(cs.OpSetDash{Dash: model.DashPattern{Array: dashes, Phase: offset}})
}

func (g *group) SetStrokeOptions(opts backend.StrokeOptions) {
	g.stream.Ops(
		cs.OpSetLineCap{Style: uint8(opts.LineCap)},
		cs.OpSetLineJoin{Style: uint8(opts.LineJoin)},
		cs.OpSetMiterLimit{Limit: opts.MiterLimit},
	)
}

func (g *group) GetTransform() matrix.Transform {
	m := g.stream.State.Matrix
	return matrix.New(m[0], m[1], m[2], m[3], m[4], m[5])
}

// Modifies the current transformation matrix (CTM)
// by applying `mt` as an additional transformation.
// The new transformation of user space takes place
// after any existing transformation.
func (g *group) Transform(mt matrix.Transform) {
	g.stream.Transform(model.Matrix{mt.A, mt.B, mt.C, mt.D, mt.E, mt.F})
}

// group implements backend.Canvas and
// is represented by a XObjectForm in PDF
type group struct {
	cache

	stream cs.GraphicStream

	// shared (gopdfgo): obiekt grupy zapisany przez DrawSharedGroup, wskazywany przy każdym kolejnym
	// rysowaniu (zob. backend.FilterCanvas)
	shared *model.XObjectTransparencyGroup
	// gopdfgo: form – obiekt grupy przezroczystości zapisany przez transparencyGroup przy formLen
	// operacjach strumienia; ta sama grupa rysowana wiele razy (kopie rozmycia filtra CSS) trafia do
	// pliku raz
	form    *model.XObjectTransparencyGroup
	formLen int

	// marking (gopdfgo): oznaczanie treści strony w PDF z tagami (ADR 0033, tagged.go); nil w grupach,
	// wzorcach i maskach oraz bez tagów
	marking *markState

	// gopdfgo: pomijanie tekstu poza widocznym wycinkiem (ADR 0041, cull.go); texts to liczba tekstów
	// przekazanych do DrawText, culled – pominiętych. Grupy pośrednie (NewGroup) zaczynają bez
	// pomijania: ich układ współrzędnych bywa niezależny od miejsca użycia (wzorce, maski).
	cull          textCull
	texts, culled int
}

// transparencyGroup (gopdfgo) zwraca grupę przezroczystości z treścią g, tę samą przy kolejnych
// wywołaniach, dopóki do strumienia nie dopisano nic nowego.
func (g *group) transparencyGroup() *model.XObjectTransparencyGroup {
	if g.form != nil && g.formLen == g.stream.OpsLen() {
		return g.form
	}
	content := g.stream.ToGroupXFormObject(compressStreams) // gopdfgo: wzorce w formie pośredniej (zob. ToGroupXFormObject)
	g.form = &model.XObjectTransparencyGroup{
		XObjectForm: *content,
		Group:       model.TransparencyGroup{CS: model.ColorSpaceRGB, I: true},
	}
	g.formLen = g.stream.OpsLen()
	return g.form
}

// SetAlphaMaskFromAlpha (gopdfgo, backend.AlphaMaskFromAlpha): maska miękka z kanału alfa grupy mask
// (ISO 32000-1 § 11.6.5.2, /S /Alpha), z funkcją przejścia /TR podaną próbkami (nil: tożsamość).
// Grupa jest współdzielona z DrawWithOpacity (zob. transparencyGroup).
func (g *group) SetAlphaMaskFromAlpha(mask backend.Canvas, transfer []fl) {
	inner := mask.(*group).transparencyGroup()
	soft := model.SoftMaskDict{S: model.ObjName("Alpha")}
	if len(transfer) != 0 {
		samples := make([]byte, len(transfer))
		for i, v := range transfer {
			samples[i] = byte(min(255, max(0, v*255+0.5)))
		}
		soft.TR = &model.FunctionDict{
			FunctionType: model.FunctionSampled{
				Stream:        model.Stream{Content: samples},
				Size:          []int{len(samples)},
				BitsPerSample: 8,
			},
			Domain: []model.Range{{0, 1}},
			Range:  []model.Range{{0, 1}},
		}
	}
	// gopdfgo: maska w układzie znormalizowanym, z grupą współdzieloną z DrawWithOpacity w środku
	// (zob. contentstream.SetSoftMaskState)
	g.stream.SetSoftMaskState(&model.GraphicState{SMask: soft}, inner, inner.BBox,
		model.TransparencyGroup{CS: model.ColorSpaceRGB, I: true}, g.maskLimit())
}

func newGroup(cache cache,
	left, top, right, bottom fl,
) group {
	return group{
		cache:  cache,
		stream: cs.NewGraphicStream(model.Rectangle{Llx: left, Lly: top, Urx: right, Ury: bottom}), // y grows downward
	}
}

func (g *group) State() backend.GraphicState { return g }

// outputPage implements backend.Page
type outputPage struct {
	page model.PageObject // the content stream is written in `group`

	customMediaBox *model.Rectangle // overing bbox

	embeddedFiles map[string]*model.FileSpec
	// gopdfgo: pola podpisu strony (signature.go), dopisywane do /AcroForm w Output.Finalize
	signatureFields []*model.FormFieldDict
	group
}

func newContextPage(left, top, right, bottom fl,
	embeddedFiles map[string]*model.FileSpec,
	cache cache,
) *outputPage {
	out := &outputPage{
		embeddedFiles: embeddedFiles,
		group:         newGroup(cache, left, top, right, bottom),
	}
	return out
}

// update the underlying PageObject with the content stream
func (cp *outputPage) finalize() {
	// the MediaBox is the unsclaled BBox. TODO: why ?
	cp.stream.ApplyToPageObject(&cp.page, compressStreams)
	if cp.customMediaBox != nil {
		cp.page.MediaBox = cp.customMediaBox
	}
}

func (cp *outputPage) AddInternalLink(xMin, yMin, xMax, yMax fl, anchorName string) {
	an := model.AnnotationDict{
		BaseAnnotation: model.BaseAnnotation{
			Rect: model.Rectangle{Llx: xMin, Lly: yMin, Urx: xMax, Ury: yMax},
			F:    model.APrint, // gopdfgo: flaga drukowania, wymagana przez PDF/A (ISO 19005-2 § 6.3.2)
		},
		Subtype: model.AnnotationLink{
			BS:   &model.BorderStyle{W: model.ObjFloat(0)},
			Dest: model.DestinationString(anchorName),
		},
	}
	cp.addAnnotation(&an) // gopdfgo: z elementem odnośnika dla PDF z tagami (tagged.go)
}

func (cp *outputPage) AddExternalLink(xMin, yMin, xMax, yMax fl, url string) {
	an := model.AnnotationDict{
		BaseAnnotation: model.BaseAnnotation{
			Rect: model.Rectangle{Llx: xMin, Lly: yMin, Urx: xMax, Ury: yMax},
			F:    model.APrint, // gopdfgo: flaga drukowania, wymagana przez PDF/A (ISO 19005-2 § 6.3.2)
		},
		Subtype: model.AnnotationLink{
			BS: &model.BorderStyle{W: model.ObjFloat(0)},
			A:  model.Action{ActionType: model.ActionURI{URI: url}},
		},
	}
	cp.addAnnotation(&an) // gopdfgo: z elementem odnośnika dla PDF z tagami (tagged.go)
}

// Add file annotation on the current page
func (cp *outputPage) AddFileAnnotation(xMin, yMin, xMax, yMax fl, fileID string) {
	// gopdfgo: pliku, którego nie udało się pobrać (ostrzeżenie już zgłoszone), nie ma w mapie; adnotacja
	// pliku bez /FS jest niepoprawna (ISO 32000-1 § 12.5.6.15, FS wymagany), więc ją pomijamy. Źródło
	// zapisywało adnotację ze wskaźnikiem nil i kończyło się paniką.
	if cp.embeddedFiles[fileID] == nil {
		return
	}
	rect := model.Rectangle{Llx: xMin, Lly: yMin, Urx: xMax, Ury: yMax}
	an := model.AnnotationDict{
		BaseAnnotation: model.BaseAnnotation{
			Rect: rect,
			F:    model.APrint, // gopdfgo: jak wyżej
			AP: &model.AppearanceDict{
				// gopdfgo: pusta, ale niezerowa treść, żeby wygląd został zapisany jako strumień, a nie
				// słownik (ISO 32000-1 § 12.5.5; ISO 19005-2/3 § 6.3.3: N ma być strumieniem wyglądu).
				// Źródło zostawiało treść nil i wpis N wskazywał słownik bez strumienia.
				N: model.AppearanceEntry{"": &model.XObjectForm{
					ContentStream: model.ContentStream{Stream: model.Stream{Content: []byte{}}},
					BBox:          rect,
				}},
			},
		},
		Subtype: model.AnnotationFileAttachment{
			FS: cp.embeddedFiles[fileID],
		},
	}
	cp.addAnnotation(&an) // gopdfgo: z elementem odnośnika dla PDF z tagami (tagged.go)
}

// pageMark (gopdfgo): miejsce w treści strony (backend.ResumablePage) i granica form masek tej strony.
type pageMark struct {
	stream    cs.StreamMark
	maskLimit [2]fl
}

// MarkContent (gopdfgo) zapamiętuje bieżące miejsce w treści strony (backend.ResumablePage).
func (cp *outputPage) MarkContent() any {
	return pageMark{stream: cp.stream.Mark(), maskLimit: *cp.cache.maskLimit}
}

// ResumeContent (gopdfgo) wraca do miejsca zapamiętanego przez MarkContent (backend.ResumablePage).
// Granica form masek miękkich zależy od rozmiaru strony (zob. AddPage), więc na czas dorysowania
// wraca do wartości tej strony; finish przywraca wartość bieżącą.
func (cp *outputPage) ResumeContent(mark any) (finish func(), ok bool) {
	m, isMark := mark.(pageMark)
	if !isMark {
		return nil, false
	}
	restores, ok := cp.stream.ResumeAt(m.stream)
	if !ok {
		return nil, false
	}
	current := *cp.cache.maskLimit
	*cp.cache.maskLimit = m.maskLimit
	return func() {
		for range restores {
			_ = cp.stream.RestoreState() // stan zapisany w Mark, więc wywołania są zrównoważone
		}
		*cp.cache.maskLimit = current
	}, true
}

// FlushContent (gopdfgo) zapisuje treść strony sprzed miejsca mark (całą, gdy mark jest nil) w postaci
// skompresowanej (backend.ResumablePage, zob. contentstream.GraphicStream.Flush).
func (cp *outputPage) FlushContent(mark any) {
	n := -1
	if m, isMark := mark.(pageMark); isMark {
		n = m.stream.Offset() - cp.stream.Flushed()
	}
	cp.stream.Flush(n)
}

// Adjust the media boxes
func (cp *outputPage) SetMediaBox(left fl, top fl, right fl, bottom fl) {
	cp.customMediaBox = &model.Rectangle{Llx: left, Lly: top, Urx: right, Ury: bottom}
}

// SetRotation (gopdfgo) ustawia wpis /Rotate strony (backend.RotatablePage).
func (cp *outputPage) SetRotation(degrees int) {
	switch (degrees%360 + 360) % 360 {
	case 90:
		cp.page.Rotate = model.Quarter
	case 180:
		cp.page.Rotate = model.Half
	case 270:
		cp.page.Rotate = model.ThreeQuarter
	default:
		cp.page.Rotate = model.Zero
	}
}

func (cp *outputPage) SetTrimBox(left fl, top fl, right fl, bottom fl) {
	cp.page.TrimBox = &model.Rectangle{Llx: left, Lly: top, Urx: right, Ury: bottom}
}

func (cp *outputPage) SetBleedBox(left fl, top fl, right fl, bottom fl) {
	cp.page.BleedBox = &model.Rectangle{Llx: left, Lly: top, Urx: right, Ury: bottom}
}

// graphic operations

// Returns the current page rectangle
func (g *group) GetBoundingBox() (left, top, right, bottom fl) {
	bbox := g.stream.BoundingBox
	return bbox.Llx, bbox.Lly, bbox.Urx, bbox.Ury
}

// Updates the current page rectangle
func (g *group) SetBoundingBox(left, top, right, bottom fl) {
	bbox := &g.stream.BoundingBox
	bbox.Llx = left
	bbox.Lly = top
	bbox.Urx = right
	bbox.Ury = bottom
}

// OnNewStack save the current graphic stack,
// execute the given closure, and restore the stack.
// If an error is encoutered, the stack is still restored
// and the error is returned
func (g *group) OnNewStack(task func()) {
	g.closeAtStack() // gopdfgo: ciąg treści oznaczonej nie przecina q i Q (zob. tagged.go)
	g.stream.SaveState()
	cull := g.cull // gopdfgo: stan pomijania tekstu należy do stanu graficznego (cull.go)
	task()
	g.cull = cull
	g.closeAtStack()
	_ = g.stream.RestoreState() // the calls are balanced
}

// NewGroup creates a new drawing target with the given
// bounding box.
func (g *group) NewGroup(x fl, y fl, width fl, height fl) backend.Canvas {
	out := newGroup(g.cache, x, y, x+width, y+height)
	// gopdfgo: grupa dziedziczy stan graficzny z miejsca użycia, więc jej kolory nie są znane
	// (zob. ForgetColors; test WPT clip-text-descendants)
	out.stream.ForgetColors()
	return &out
}

// DrawGroup add the `gr` content to the current target. It will panic
// if `gr` was not created with `AddGroup`
func (g *group) DrawWithOpacity(opacity fl, gr backend.Canvas) {
	// gopdfgo: grupa rysowana kilka razy jest zapisywana raz (zob. transparencyGroup); źródło tworzyło
	// nowy obiekt przy każdym rysowaniu
	form := gr.(*group).transparencyGroup()
	g.beginContent() // gopdfgo: zob. tagged.go
	g.stream.SetFillAlpha(opacity)
	g.stream.SetStrokeAlpha(opacity)
	g.stream.AddXObject(form)
}

// DrawCopyWithOpacity (gopdfgo, backend.CopyDrawer): jak DrawWithOpacity, ale tekst grupy jest
// wyłączony z wydobywania tekstu: rysunek leży w treści oznaczonej /Span z pustym /ActualText
// (ISO 32000-1 § 14.9.4). Służy powtórzeniom treści (kopie rozmycia filtra CSS), które inaczej
// pdftotext i kopiowanie z przeglądarki zwracałyby wielokrotnie.
func (g *group) DrawCopyWithOpacity(opacity fl, gr backend.Canvas) {
	g.holdMarked(func() { // gopdfgo: ciąg /Span wewnątrz treści oznaczonej (zob. tagged.go)
		g.stream.Ops(cs.OpBeginMarkedContent{
			Tag:        "Span",
			Properties: cs.PropertyListDict{"ActualText": model.ObjStringLiteral("")},
		})
		g.DrawWithOpacity(opacity, gr)
		g.stream.Ops(cs.OpEndMarkedContent{})
	})
}

// maskLimit (gopdfgo) zwraca limit rozmiaru formy maski miękkiej dla bieżącej strony.
func (g *group) maskLimit() [2]fl {
	if g.cache.maskLimit == nil {
		return [2]fl{}
	}
	return *g.cache.maskLimit
}

func (g *group) drawMask(app *cs.GraphicStream) {
	transparency := app.ToGroupXFormObject(compressStreams) // gopdfgo: jw.
	g.stream.SetAlphaMask(transparency, g.maskLimit())
}

// Adds a rectangle of the given size to the current path,
// at position “(x, y)“ in user-space coordinates.
// (X,Y) coordinates are the top left corner of the rectangle.
func (g *group) Rectangle(x fl, y fl, width fl, height fl) {
	g.startPath() // gopdfgo: zob. tagged.go
	g.stream.Ops(cs.OpRectangle{X: x, Y: y, W: width, H: height})
}

// A drawing operator that fills the current path
// according to the current fill rule,
// (each sub-path is implicitly closed before being filled).
// After `fill`, the current path will is cleared
func (g *group) Paint(op backend.PaintOp) {
	fill := op&(backend.FillEvenOdd|backend.FillNonZero) != 0
	stroke := op&backend.Stroke != 0
	evenOdd := op&backend.FillEvenOdd != 0
	g.paintPath(fill || stroke) // gopdfgo: zob. tagged.go
	if fill && stroke {
		if evenOdd {
			g.stream.Ops(cs.OpEOFillStroke{})
		} else {
			g.stream.Ops(cs.OpFillStroke{})
		}
	} else if fill {
		if evenOdd {
			g.stream.Ops(cs.OpEOFill{})
		} else {
			g.stream.Ops(cs.OpFill{})
		}
	} else if stroke {
		g.stream.Ops(cs.OpStroke{})
	} else {
		g.stream.Ops(cs.OpEndPath{})
	}
}

// Begin a new sub-path.
// After this call the current point will be “(x, y)“.
func (g *group) MoveTo(x fl, y fl) {
	g.startPath() // gopdfgo: zob. tagged.go
	g.stream.Ops(cs.OpMoveTo{X: x, Y: y})
}

// Adds a line to the path from the current point
// to position “(x, y)“ in user-space coordinates.
// After this call the current point will be “(x, y)“.
// A current point must be defined before using this method.
func (g *group) LineTo(x fl, y fl) {
	g.stream.Ops(cs.OpLineTo{X: x, Y: y})
}

// Add cubic Bézier curve to current path.
// The curve shall extend to “(x3, y3)“ using “(x1, y1)“ and “(x2,
// y2)“ as the Bézier control points.
func (g *group) CubicTo(x1, y1, x2, y2, x3, y3 fl) {
	g.stream.Ops(cs.OpCubicTo{X1: x1, Y1: y1, X2: x2, Y2: y2, X3: x3, Y3: y3})
}

// ClosePath close the current path, which will apply line join style.
func (g *group) ClosePath() { g.stream.Ops(cs.OpClosePath{}) }

// DrawRasterImage draws the given image at the current point
func (g *group) DrawRasterImage(img backend.RasterImage, width fl, height fl) {
	// check the global cache
	obj, has := g.images[img.ID]
	if !has {
		var err error
		obj, _, err = cs.ParseImage(img.Content, img.MimeType)
		if err != nil {
			logger.WarningLogger.Printf("failed to process image: %s", err)
			g.images[img.ID] = nil // gopdfgo: jedno ostrzeżenie i jedna próba na dokument
			return
		}
		obj.Interpolate = img.Rendering == "auto"
		g.images[img.ID] = obj
	}
	if obj == nil {
		return
	}

	g.beginContent() // gopdfgo: zob. tagged.go
	g.stream.AddXObjectDims(obj, 0, height, width, -height)
}

// DrawGradient draws the given gradient at the current point.
// Solid gradient are already handled, meaning that only linear and radial
// must be taken care of.
func (g *group) DrawGradient(layout backend.GradientLayout, width fl, height fl) {
	g.beginContent()            // gopdfgo: zob. tagged.go
	if layout.Kind == "conic" { // gopdfgo: gradient stożkowy, zob. drawConicGradient
		g.drawConicGradient(layout, width, height)
		return
	}
	grad := cs.GradientComplex{
		Offsets:    layout.Positions,
		Colors:     make([][4]fl, len(layout.Colors)),
		Reapeating: layout.Reapeating,
	}
	for i, c := range layout.Colors {
		grad.Colors[i] = [4]fl{c.R, c.G, c.B, c.A}
	}

	if layout.Kind == "linear" {
		grad.Direction = cs.GradientLinear{layout.Coords[0], layout.Coords[1], layout.Coords[2], layout.Coords[3]}
	} else {
		grad.Direction = cs.GradientRadial(layout.Coords)
	}

	sh, alphaSh := grad.BuildShadings()

	g.Transform(matrix.New(1, 0, 0, layout.ScaleY, 0, 0))

	if alphaSh != nil {
		alphaStream := cs.NewGraphicStream(model.Rectangle{Llx: 0, Lly: 0, Urx: width, Ury: height})

		alphaStream.Transform(model.Matrix{1, 0, 0, layout.ScaleY, 0, 0})
		shName := alphaStream.AddShading(alphaSh)
		alphaStream.Ops(cs.OpShFill{Shading: shName})

		g.drawMask(&alphaStream)
	}

	g.stream.Shading(sh)
}
