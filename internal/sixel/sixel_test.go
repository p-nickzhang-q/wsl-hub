package sixel

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// decodeSixel is a minimal sixel DCS decoder used only to verify Encode's
// output: register definitions, the `!` horizontal repeat, `$` band
// rewind, `-` band advance, and bit 0 = top pixel of the six-pixel band.
// It returns the painted width, height and a grid of colours (zero value =
// never painted).
func decodeSixel(t *testing.T, stream []byte) (int, int, map[[2]int]color.RGBA) {
	t.Helper()
	s := string(stream)
	if !strings.HasPrefix(s, "\x1bP") || !strings.HasSuffix(s, "\x1b\\") {
		t.Fatalf("bad DCS framing: %q", s)
	}
	body := s[2 : len(s)-2]
	qi := strings.IndexByte(body, 'q')
	if qi < 0 {
		t.Fatal("no q terminator in DCS header")
	}
	if body[:qi] != "0;1;0" {
		t.Errorf("DCS header params = %q, want 0;1;0", body[:qi])
	}
	data := body[qi+1:]
	grid := map[[2]int]color.RGBA{}
	registers := map[int]color.RGBA{}
	cur := color.RGBA{}
	var x, bandTop, maxW, maxH int
	repeat, pending := 0, false
	i := 0
	nums := func() []int {
		var out []int
		for i < len(data) {
			v, digits := 0, false
			for i < len(data) && data[i] >= '0' && data[i] <= '9' {
				v = v*10 + int(data[i]-'0')
				digits = true
				i++
			}
			if !digits {
				break
			}
			out = append(out, v)
			if i < len(data) && data[i] == ';' {
				i++
				continue
			}
			break
		}
		return out
	}
	for i < len(data) {
		c := data[i]
		switch {
		case c == '#':
			i++
			p := nums()
			if len(p) == 0 {
				t.Fatal("empty color command")
			}
			if len(p) >= 5 && p[1] == 2 {
				r := color.RGBA{uint8(p[2] * 255 / 100), uint8(p[3] * 255 / 100), uint8(p[4] * 255 / 100), 255}
				registers[p[0]] = r
				cur = r
			} else if len(p) == 1 {
				// Register selection without redefinition.
				r, ok := registers[p[0]]
				if !ok {
					t.Fatalf("select of undefined register %d", p[0])
				}
				cur = r
			} else {
				t.Fatalf("bad color command params %v", p)
			}
		case c == '!':
			i++
			p := nums()
			if len(p) != 1 {
				t.Fatalf("bad repeat params %v", p)
			}
			repeat, pending = p[0], true
		case c == '$':
			x = 0
			i++
		case c == '-':
			if x > maxW {
				maxW = x
			}
			bandTop += 6
			x = 0
			i++
		case c >= '?' && c <= '~':
			v := int(c) - 0x3F
			n := 1
			if pending {
				n, pending = repeat, false
				repeat = 0
			}
			for k := 0; k < n; k++ {
				col := x + k
				for r := 0; r < 6; r++ {
					if v&(1<<r) != 0 {
						grid[[2]int{col, bandTop + r}] = cur
					}
				}
			}
			x += n
			if x > maxW {
				maxW = x
			}
			i++
		default:
			t.Fatalf("unexpected byte %q at %d", c, i)
		}
	}
	if x > maxW {
		maxW = x
	}
	for pos := range grid {
		if pos[1]+1 > maxH {
			maxH = pos[1] + 1
		}
	}
	return maxW, maxH, grid
}

func TestFitAspectAndBounds(t *testing.T) {
	cases := []struct {
		iw, ih, cols, rows int
		wantW, wantH       float64
	}{
		{100, 100, 80, 24, 2, 1},  // square → width/height = 2·A = 2
		{200, 100, 80, 24, 4, 1},  // wide → 4
		{50, 200, 80, 24, 0.5, 1}, // tall → 0.5
	}
	for _, c := range cases {
		w, h := Fit(c.iw, c.ih, c.cols, c.rows)
		if w <= 0 || h <= 0 {
			t.Fatalf("Fit(%d,%d,%d,%d) = %d,%d", c.iw, c.ih, c.cols, c.rows, w, h)
		}
		if w > 10*c.cols || h > 10*c.rows {
			t.Errorf("Fit(%d,%d,%d,%d) = %d,%d exceeds box", c.iw, c.ih, c.cols, c.rows, w, h)
		}
		got := float64(w) / float64(h)
		if diff := got - c.wantW; diff < -0.05 || diff > 0.05 {
			t.Errorf("Fit(%d,%d,%d,%d) aspect = %f, want ~%f", c.iw, c.ih, c.cols, c.rows, got, c.wantW)
		}
	}
	if w, h := Fit(0, 10, 80, 24); w != 0 || h != 0 {
		t.Errorf("degenerate Fit = %d,%d", w, h)
	}
}

func TestEncodeRoundTripLossless(t *testing.T) {
	// A four-colour 24×12 image encoded at its own size: the box resize is
	// the identity and the palette holds all four colours, so the decoded
	// pixels must match the source exactly.
	src := image.NewRGBA(image.Rect(0, 0, 24, 12))
	quad := [2][2]color.RGBA{
		{{255, 0, 0, 255}, {0, 0, 0, 255}},
		{{0, 255, 0, 255}, {255, 255, 255, 255}},
	}
	for y := 0; y < 12; y++ {
		for x := 0; x < 24; x++ {
			src.Set(x, y, quad[min(x/12, 1)][min(y/6, 1)])
		}
	}
	stream := Encode(src, 24, 12, DefaultMaxColors)
	if stream == nil {
		t.Fatal("nil stream")
	}
	w, h, grid := decodeSixel(t, stream)
	if w != 24 || h != 12 {
		t.Fatalf("decoded size = %d×%d, want 24×12", w, h)
	}
	for y := 0; y < 12; y++ {
		for x := 0; x < 24; x++ {
			got := grid[[2]int{x, y}]
			want := src.RGBAAt(x, y)
			if got != want {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
	s := string(stream)
	if !strings.Contains(s, "!") {
		t.Error("expected horizontal RLE runs in stream")
	}
	if strings.Count(s, ";2;") != 4 {
		t.Errorf("expected 4 register definitions, got %d", strings.Count(s, ";2;"))
	}
}

func TestEncodeSingleColorUsesOnePass(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 30, 7))
	for y := 0; y < 7; y++ {
		for x := 0; x < 30; x++ {
			src.Set(x, y, color.RGBA{10, 20, 30, 255})
		}
	}
	stream := Encode(src, 30, 7, DefaultMaxColors)
	s := string(stream)
	if strings.Count(s, ";2;") != 1 {
		t.Errorf("single-colour image should define 1 register, got %d", strings.Count(s, ";2;"))
	}
	if strings.Contains(s, "$") {
		t.Error("single-colour band should need no overdraw pass")
	}
	w, h, grid := decodeSixel(t, stream)
	if w != 30 || h != 7 {
		t.Fatalf("decoded size = %d×%d, want 30×7", w, h)
	}
	for y := 0; y < 7; y++ {
		if grid[[2]int{0, y}] != (color.RGBA{10, 20, 30, 255}) {
			t.Errorf("row %d colour = %v", y, grid[[2]int{0, y}])
		}
	}
}

func TestEncodePartialBandAndEmpty(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			src.Set(x, y, color.RGBA{1, 2, 3, 255})
		}
	}
	// 10 rows = one full band plus a 4-row partial band.
	stream := Encode(src, 10, 10, DefaultMaxColors)
	w, h, _ := decodeSixel(t, stream)
	if w != 10 || h != 10 {
		t.Fatalf("decoded size = %d×%d, want 10×10", w, h)
	}
	if Encode(nil, 10, 10, 0) != nil || Encode(src, 0, 5, 0) != nil {
		t.Error("degenerate Encode should return nil")
	}
}
