// Command brandgen deterministically renders Taypza's SVG, PNG, ICO, and Linux
// hicolor icon assets from a single geometric definition. Run it from the
// repository root with: go run ./tools/brandgen
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	brandPurple = "#7C4DFF"
	brandBlue   = "#2F7BFF"
	brandNavy   = "#101B33"
)

var (
	purple = colorFromHex(brandPurple)
	blue   = colorFromHex(brandBlue)
	navy   = colorFromHex(brandNavy)
	white  = rgba{1, 1, 1, 1}
)

type rgba struct {
	r, g, b, a float64
}

func colorFromHex(value string) rgba {
	value = strings.TrimPrefix(value, "#")
	if len(value) != 6 {
		panic("invalid hex color " + value)
	}
	parse := func(s string) float64 {
		n, err := strconv.ParseUint(s, 16, 8)
		if err != nil {
			panic(err)
		}
		return float64(n) / 255
	}
	return rgba{parse(value[0:2]), parse(value[2:4]), parse(value[4:6]), 1}
}

type shape interface {
	dist(x, y float64) float64
}

type roundedRect struct {
	x, y, w, h, r float64
}

func (s roundedRect) dist(x, y float64) float64 {
	px := math.Abs(x-(s.x+s.w/2)) - (s.w/2 - s.r)
	py := math.Abs(y-(s.y+s.h/2)) - (s.h/2 - s.r)
	outside := math.Hypot(math.Max(px, 0), math.Max(py, 0))
	inside := math.Min(math.Max(px, py), 0)
	return outside + inside - s.r
}

type capsule struct {
	ax, ay, bx, by, r float64
}

func (s capsule) dist(x, y float64) float64 {
	px, py := x-s.ax, y-s.ay
	bx, by := s.bx-s.ax, s.by-s.ay
	denom := bx*bx + by*by
	t := 0.0
	if denom != 0 {
		t = (px*bx + py*by) / denom
		t = math.Max(0, math.Min(1, t))
	}
	return math.Hypot(px-bx*t, py-by*t) - s.r
}

type ring struct {
	cx, cy, radius, halfWidth float64
}

func (s ring) dist(x, y float64) float64 {
	return math.Abs(math.Hypot(x-s.cx, y-s.cy)-s.radius) - s.halfWidth
}

type arc struct {
	cx, cy, radius, halfWidth, start, end float64
}

func (s arc) dist(x, y float64) float64 {
	dx, dy := x-s.cx, y-s.cy
	theta := math.Atan2(dy, dx)
	if theta < 0 {
		theta += 2 * math.Pi
	}
	inArc := false
	if s.start <= s.end {
		inArc = theta >= s.start && theta <= s.end
	} else {
		inArc = theta >= s.start || theta <= s.end
	}
	if inArc {
		return math.Abs(math.Hypot(dx, dy)-s.radius) - s.halfWidth
	}
	d1 := math.Hypot(dx-s.radius*math.Cos(s.start), dy-s.radius*math.Sin(s.start))
	d2 := math.Hypot(dx-s.radius*math.Cos(s.end), dy-s.radius*math.Sin(s.end))
	return math.Min(d1, d2) - s.halfWidth
}

type scaledShape struct {
	inner         shape
	scale, tx, ty float64
}

func (s scaledShape) dist(x, y float64) float64 {
	return s.inner.dist((x-s.tx)/s.scale, (y-s.ty)/s.scale) * s.scale
}

type paint func(x, y float64) rgba

func solid(c rgba) paint {
	return func(float64, float64) rgba { return c }
}

type stop struct {
	t float64
	c rgba
}

func linearPaint(x1, y1, x2, y2 float64, stops []stop) paint {
	dx, dy := x2-x1, y2-y1
	denom := dx*dx + dy*dy
	return func(x, y float64) rgba {
		t := 0.0
		if denom != 0 {
			t = ((x-x1)*dx + (y-y1)*dy) / denom
		}
		t = math.Max(0, math.Min(1, t))
		for i := 1; i < len(stops); i++ {
			if t <= stops[i].t {
				span := stops[i].t - stops[i-1].t
				u := 0.0
				if span != 0 {
					u = (t - stops[i-1].t) / span
				}
				a, b := stops[i-1].c, stops[i].c
				return rgba{
					r: a.r + (b.r-a.r)*u,
					g: a.g + (b.g-a.g)*u,
					b: a.b + (b.b-a.b)*u,
					a: a.a + (b.a-a.a)*u,
				}
			}
		}
		return stops[len(stops)-1].c
	}
}

func localPaint(scale, tx, ty float64, p paint) paint {
	return func(x, y float64) rgba {
		return p((x-tx)/scale, (y-ty)/scale)
	}
}

type layer struct {
	shape   shape
	paint   paint
	opacity float64
}

type scene struct {
	width, height int
	layers        []layer
}

func render(s scene) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, s.width, s.height))
	for py := 0; py < s.height; py++ {
		y := float64(py) + 0.5
		for px := 0; px < s.width; px++ {
			x := float64(px) + 0.5
			var pr, pg, pb, pa float64
			for _, l := range s.layers {
				coverage := 0.5 - l.shape.dist(x, y)
				if coverage <= 0 {
					continue
				}
				if coverage > 1 {
					coverage = 1
				}
				c := l.paint(x, y)
				alpha := coverage * l.opacity * c.a
				if alpha <= 0 {
					continue
				}
				inv := 1 - alpha
				pr = c.r*alpha + pr*inv
				pg = c.g*alpha + pg*inv
				pb = c.b*alpha + pb*inv
				pa = alpha + pa*inv
			}
			if pa <= 0 {
				img.SetNRGBA(px, py, color.NRGBA{})
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(clamp01(pr/pa) * 255)),
				G: uint8(math.Round(clamp01(pg/pa) * 255)),
				B: uint8(math.Round(clamp01(pb/pa) * 255)),
				A: uint8(math.Round(clamp01(pa) * 255)),
			})
		}
	}
	return img
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Stroke primitives are shared by the SDF renderer and the SVG writer so that
// vector and bitmap assets have identical geometry.
type strokeKind int

const (
	strokeLine strokeKind = iota
	strokeCircle
	strokeArc
)

type strokePrimitive struct {
	kind       strokeKind
	width      float64
	ax, ay     float64
	bx, by     float64
	cx, cy     float64
	radius     float64
	start, end float64 // degrees; end > start, non-wrapping
}

func line(ax, ay, bx, by, width float64) strokePrimitive {
	return strokePrimitive{kind: strokeLine, ax: ax, ay: ay, bx: bx, by: by, width: width}
}

func circle(cx, cy, radius, width float64) strokePrimitive {
	return strokePrimitive{kind: strokeCircle, cx: cx, cy: cy, radius: radius, width: width}
}

func arcPrimitive(cx, cy, radius, startDeg, endDeg, width float64) strokePrimitive {
	return strokePrimitive{kind: strokeArc, cx: cx, cy: cy, radius: radius, start: startDeg, end: endDeg, width: width}
}

func (p strokePrimitive) shape() shape {
	half := p.width / 2
	switch p.kind {
	case strokeLine:
		return capsule{ax: p.ax, ay: p.ay, bx: p.bx, by: p.by, r: half}
	case strokeCircle:
		return ring{cx: p.cx, cy: p.cy, radius: p.radius, halfWidth: half}
	case strokeArc:
		return arc{
			cx: p.cx, cy: p.cy, radius: p.radius, halfWidth: half,
			start: p.start * math.Pi / 180, end: p.end * math.Pi / 180,
		}
	default:
		panic("unknown stroke kind")
	}
}

func (p strokePrimitive) svg() string {
	width := formatFloat(p.width)
	switch p.kind {
	case strokeLine:
		return fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke-width="%s"/>`,
			formatFloat(p.ax), formatFloat(p.ay), formatFloat(p.bx), formatFloat(p.by), width)
	case strokeCircle:
		return fmt.Sprintf(`<circle cx="%s" cy="%s" r="%s" stroke-width="%s"/>`,
			formatFloat(p.cx), formatFloat(p.cy), formatFloat(p.radius), width)
	case strokeArc:
		x1 := p.cx + p.radius*math.Cos(p.start*math.Pi/180)
		y1 := p.cy + p.radius*math.Sin(p.start*math.Pi/180)
		x2 := p.cx + p.radius*math.Cos(p.end*math.Pi/180)
		y2 := p.cy + p.radius*math.Sin(p.end*math.Pi/180)
		large := 0
		if math.Abs(p.end-p.start) > 180 {
			large = 1
		}
		return fmt.Sprintf(`<path d="M %s %s A %s %s 0 %d 1 %s %s" stroke-width="%s"/>`,
			formatFloat(x1), formatFloat(y1), formatFloat(p.radius), formatFloat(p.radius),
			large, formatFloat(x2), formatFloat(y2), width)
	default:
		panic("unknown stroke kind")
	}
}

func formatFloat(v float64) string {
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', 4, 64)
}

func svgElements(primitives []strokePrimitive) string {
	var b strings.Builder
	for _, p := range primitives {
		b.WriteString("    ")
		b.WriteString(p.svg())
		b.WriteString("\n")
	}
	return b.String()
}

func symbolPrimitives() []strokePrimitive {
	return []strokePrimitive{
		line(140, 166, 372, 166, 72),            // T crossbar
		line(256, 166, 256, 278, 72),            // T stem / microphone capsule
		arcPrimitive(256, 258, 110, 0, 180, 22), // microphone cradle
		line(256, 368, 256, 414, 20),            // microphone stand
		line(192, 432, 320, 432, 20),            // microphone base
	}
}

func symbolWavePrimitives() []strokePrimitive {
	return []strokePrimitive{
		line(66, 250, 66, 316, 22),
		line(90, 268, 90, 298, 22),
		line(422, 268, 422, 298, 22),
		line(446, 250, 446, 316, 22),
	}
}

func wordmarkPrimitives() []strokePrimitive {
	return []strokePrimitive{
		// t
		line(668, 130, 668, 400, 46),
		line(630, 232, 706, 232, 46),
		line(668, 400, 716, 400, 46),
		// a
		circle(872, 312, 76, 46),
		line(948, 224, 948, 400, 46),
		// y
		line(1020, 224, 1090, 399, 46),
		line(1160, 224, 1090, 399, 46),
		line(1090, 399, 1052, 465, 46),
		// p
		line(1248, 224, 1248, 478, 46),
		circle(1312, 312, 76, 46),
		// z
		line(1460, 224, 1578, 224, 46),
		line(1578, 224, 1460, 400, 46),
		line(1460, 400, 1578, 400, 46),
		// a
		circle(1730, 312, 76, 46),
		line(1806, 224, 1806, 400, 46),
	}
}

func symbolGradientPaint() paint {
	return linearPaint(55, 130, 457, 442, []stop{
		{t: 0, c: purple},
		{t: 1, c: blue},
	})
}

func addSymbolLayers(layers []layer, scale, tx, ty float64, p paint, opacity float64) []layer {
	for _, prim := range symbolPrimitives() {
		layers = append(layers, layer{
			shape:   scaledShape{inner: prim.shape(), scale: scale, tx: tx, ty: ty},
			paint:   p,
			opacity: opacity,
		})
	}
	for _, prim := range symbolWavePrimitives() {
		layers = append(layers, layer{
			shape:   scaledShape{inner: prim.shape(), scale: scale, tx: tx, ty: ty},
			paint:   p,
			opacity: opacity * 0.88,
		})
	}
	return layers
}

func symbolSVG() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512" role="img" aria-labelledby="title desc">
  <title id="title">Taypza symbol</title>
  <desc id="desc">A geometric T combined with a microphone and sound waveform in a purple-to-blue gradient.</desc>
  <defs>
    <linearGradient id="brand" gradientUnits="userSpaceOnUse" x1="55" y1="130" x2="457" y2="442">
      <stop offset="0" stop-color="` + brandPurple + `"/>
      <stop offset="1" stop-color="` + brandBlue + `"/>
    </linearGradient>
  </defs>
  <g fill="none" stroke="url(#brand)" stroke-linecap="round" stroke-linejoin="round">
`)
	b.WriteString(svgElements(symbolPrimitives()))
	b.WriteString(svgElements(symbolWavePrimitives()))
	b.WriteString("  </g>\n</svg>\n")
	return []byte(b.String())
}

func logoSVG() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1900 560" width="1900" height="560" role="img" aria-labelledby="title desc">
  <title id="title">Taypza logo</title>
  <desc id="desc">Taypza symbol with a deep navy geometric wordmark.</desc>
  <defs>
    <linearGradient id="brand" gradientUnits="userSpaceOnUse" x1="55" y1="130" x2="457" y2="442">
      <stop offset="0" stop-color="` + brandPurple + `"/>
      <stop offset="1" stop-color="` + brandBlue + `"/>
    </linearGradient>
  </defs>
  <g transform="translate(24 -4)" fill="none" stroke="url(#brand)" stroke-linecap="round" stroke-linejoin="round">
`)
	b.WriteString(svgElements(symbolPrimitives()))
	b.WriteString(svgElements(symbolWavePrimitives()))
	b.WriteString(`  </g>
  <g transform="translate(0 -28)" fill="none" stroke="` + brandNavy + `" stroke-linecap="round" stroke-linejoin="round">
`)
	b.WriteString(svgElements(wordmarkPrimitives()))
	b.WriteString("  </g>\n</svg>\n")
	return []byte(b.String())
}

const (
	appIconMarkScale = 1.85
	appIconMarkX     = 38.4
	appIconMarkY     = -17.1
)

func appIconSVG() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" width="1024" height="1024" role="img" aria-labelledby="title desc">
  <title id="title">Taypza app icon</title>
  <desc id="desc">White microphone-T and waveform on a rounded purple-to-blue tile.</desc>
  <defs>
    <linearGradient id="tile" gradientUnits="userSpaceOnUse" x1="40" y1="40" x2="984" y2="984">
      <stop offset="0" stop-color="` + brandPurple + `"/>
      <stop offset="1" stop-color="` + brandBlue + `"/>
    </linearGradient>
    <linearGradient id="sheen" gradientUnits="userSpaceOnUse" x1="0" y1="40" x2="0" y2="700">
      <stop offset="0" stop-color="#ffffff" stop-opacity="0.16"/>
      <stop offset="1" stop-color="#ffffff" stop-opacity="0"/>
    </linearGradient>
  </defs>
  <rect x="40" y="40" width="944" height="944" rx="220" fill="url(#tile)"/>
  <rect x="40" y="40" width="944" height="944" rx="220" fill="url(#sheen)"/>
`)
	fmt.Fprintf(&b, "  <g transform=\"translate(%s %s) scale(%s)\" fill=\"none\" stroke=\"#ffffff\" stroke-linecap=\"round\" stroke-linejoin=\"round\">\n",
		formatFloat(appIconMarkX), formatFloat(appIconMarkY), formatFloat(appIconMarkScale))
	b.WriteString(svgElements(symbolPrimitives()))
	b.WriteString("  </g>\n")
	fmt.Fprintf(&b, "  <g transform=\"translate(%s %s) scale(%s)\" opacity=\"0.88\" fill=\"none\" stroke=\"#ffffff\" stroke-linecap=\"round\" stroke-linejoin=\"round\">\n",
		formatFloat(appIconMarkX), formatFloat(appIconMarkY), formatFloat(appIconMarkScale))
	b.WriteString(svgElements(symbolWavePrimitives()))
	b.WriteString("  </g>\n</svg>\n")
	return []byte(b.String())
}

func symbolScene() scene {
	layers := addSymbolLayers(nil, 1, 0, 0, symbolGradientPaint(), 1)
	return scene{width: 512, height: 512, layers: layers}
}

func logoScene() scene {
	layers := addSymbolLayers(nil, 1, 24, -4, localPaint(1, 24, -4, symbolGradientPaint()), 1)
	navyPaint := solid(navy)
	for _, prim := range wordmarkPrimitives() {
		layers = append(layers, layer{
			shape:   scaledShape{inner: prim.shape(), scale: 1, tx: 0, ty: -28},
			paint:   navyPaint,
			opacity: 1,
		})
	}
	return scene{width: 1900, height: 560, layers: layers}
}

func appIconScene(size int) scene {
	scale := float64(size) / 1024
	shapeOf := func(s shape) shape {
		return scaledShape{inner: s, scale: scale, tx: 0, ty: 0}
	}
	tile := roundedRect{x: 40, y: 40, w: 944, h: 944, r: 220}
	layers := []layer{
		{
			shape: shapeOf(tile),
			paint: linearPaint(40, 40, 984, 984, []stop{
				{t: 0, c: purple},
				{t: 1, c: blue},
			}),
			opacity: 1,
		},
		{
			shape: shapeOf(tile),
			paint: linearPaint(0, 40, 0, 700, []stop{
				{t: 0, c: rgba{1, 1, 1, 0.16}},
				{t: 1, c: rgba{1, 1, 1, 0}},
			}),
			opacity: 1,
		},
	}
	whitePaint := solid(white)
	markScale := appIconMarkScale * scale
	markX := appIconMarkX * scale
	markY := appIconMarkY * scale
	layers = addSymbolLayers(layers, markScale, markX, markY, whitePaint, 1)
	// Wave bars use 0.88 opacity. addSymbolLayers already applies 0.88 to its
	// wave bars, matching the SVG.
	return scene{width: size, height: size, layers: layers}
}

func pngBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeICOBMP(img *image.NRGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	maskRowBytes := ((w + 31) / 32) * 4
	pixelBytes := w * h * 4
	maskBytes := maskRowBytes * h
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(pixelBytes+maskBytes))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	for y := h - 1; y >= 0; y-- {
		row := make([]byte, maskRowBytes)
		for x := 0; x < w; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				row[x/8] |= 0x80 >> (uint(x) % 8)
			}
		}
		buf.Write(row)
	}
	return buf.Bytes()
}

func encodeICO(images map[int]*image.NRGBA, sizes []int) ([]byte, error) {
	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for _, size := range sizes {
		img := images[size]
		if img == nil {
			return nil, fmt.Errorf("missing ICO image for %d", size)
		}
		var data []byte
		if size >= 256 {
			pngData, err := pngBytes(img)
			if err != nil {
				return nil, err
			}
			data = pngData
		} else {
			data = encodeICOBMP(img)
		}
		entries = append(entries, entry{size: size, data: data})
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)
		buf.WriteByte(dim)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(e.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes(), nil
}

func writeIfChanged(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, len(data))
	return nil
}

func writePNG(path string, img image.Image) error {
	data, err := pngBytes(img)
	if err != nil {
		return err
	}
	return writeIfChanged(path, data)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "brandgen: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	symbolSVGData := symbolSVG()
	if err := writeIfChanged("assets/branding/taypza-symbol.svg", symbolSVGData); err != nil {
		return err
	}
	if err := writeIfChanged("assets/branding/taypza-logo.svg", logoSVG()); err != nil {
		return err
	}
	if err := writeIfChanged("assets/branding/taypza-app-icon.svg", appIconSVG()); err != nil {
		return err
	}
	if err := writeIfChanged("cmd/voxtype/assets/taypza-symbol.svg", symbolSVGData); err != nil {
		return err
	}

	symbolImg := render(symbolScene())
	if err := writePNG("assets/branding/taypza-symbol.png", symbolImg); err != nil {
		return err
	}
	logoImg := render(logoScene())
	if err := writePNG("assets/branding/taypza-logo.png", logoImg); err != nil {
		return err
	}
	iconImg := render(appIconScene(1024))
	iconPNG, err := pngBytes(iconImg)
	if err != nil {
		return err
	}
	if err := writeIfChanged("assets/branding/taypza-app-icon.png", iconPNG); err != nil {
		return err
	}
	if err := writeIfChanged("cmd/voxtype/assets/taypza-app-icon.png", iconPNG); err != nil {
		return err
	}

	icoSizes := []int{16, 24, 32, 48, 64, 128, 256}
	icoImages := make(map[int]*image.NRGBA, len(icoSizes))
	for _, size := range icoSizes {
		icoImages[size] = render(appIconScene(size))
	}
	icoData, err := encodeICO(icoImages, icoSizes)
	if err != nil {
		return err
	}
	if err := writeIfChanged("assets/branding/taypza.ico", icoData); err != nil {
		return err
	}

	linuxSizes := []int{16, 24, 32, 48, 64, 128, 256, 512}
	for _, size := range linuxSizes {
		img := render(appIconScene(size))
		path := filepath.Join("packaging", "linux", "hicolor",
			fmt.Sprintf("%dx%d", size, size), "apps", "com.taypza.Taypza.png")
		if err := writePNG(path, img); err != nil {
			return err
		}
	}
	return nil
}
