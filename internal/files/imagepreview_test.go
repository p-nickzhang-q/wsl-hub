package files

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func gradientPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func TestIsImageExt(t *testing.T) {
	for _, n := range []string{"a.png", "a.PNG", "b.jpg", "c.jpeg", "d.gif", "e.webp", "f.bmp"} {
		if !IsImageExt(n) {
			t.Errorf("IsImageExt(%q) = false", n)
		}
	}
	for _, n := range []string{"a.txt", "a.svg", "a.pdf", "a", ".png.txt"} {
		if IsImageExt(n) {
			t.Errorf("IsImageExt(%q) = true", n)
		}
	}
}

func TestDecodeImageFormats(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "g.png")
	if err := os.WriteFile(pngPath, gradientPNG(64, 32), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := DecodeImage(pngPath, 0)
	if err != nil {
		t.Fatalf("png decode: %v", err)
	}
	if img.Animated != 1 || img.Img.Bounds().Dx() != 64 || img.Img.Bounds().Dy() != 32 {
		t.Errorf("png = %+v", img)
	}

	// Animated GIF: two frames, both decoded config-wise, first frame shown.
	gifPath := filepath.Join(dir, "anim.gif")
	g := &gif.GIF{
		Image: []*image.Paletted{
			image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}),
			image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}),
		},
		Delay: []int{10, 10},
	}
	var gb bytes.Buffer
	if err := gif.EncodeAll(&gb, g); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, gb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err = DecodeImage(gifPath, 0)
	if err != nil {
		t.Fatalf("gif decode: %v", err)
	}
	if img.Animated != 2 {
		t.Errorf("gif frames = %d, want 2", img.Animated)
	}
	if img.Img.Bounds().Dx() != 8 {
		t.Errorf("gif frame size = %v", img.Img.Bounds())
	}
}

func TestDecodeImageCaps(t *testing.T) {
	dir := t.TempDir()
	// Oversized by the byte cap.
	big := filepath.Join(dir, "big.png")
	if err := os.WriteFile(big, gradientPNG(8, 8), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(big, 4); err == nil {
		t.Error("expected byte-cap rejection")
	}
	// Oversized by the pixel cap (6924x6924 > 48M pixels; encode a small
	// PNG but claim dimensions via a crafted header is overkill — instead
	// temporarily lower the cap is not possible (const), so check via GIF
	// config path with huge declared dimensions.
	huge := filepath.Join(dir, "huge.gif")
	var gb bytes.Buffer
	gb.WriteString("GIF89a")
	// Logical screen descriptor: 30000x30000, no GCT.
	gb.Write([]byte{0x30, 0x75, 0x75, 0xf0, 0x00, 0x00})
	if err := os.WriteFile(huge, gb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(huge, 0); err == nil {
		t.Error("expected pixel-cap rejection for huge GIF")
	}
	// Missing file.
	if _, err := DecodeImage(filepath.Join(dir, "nope.png"), 0); err == nil {
		t.Error("expected error for missing file")
	}
	// Not an image at all.
	bad := filepath.Join(dir, "bad.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(bad, 0); err == nil {
		t.Error("expected decode error for garbage")
	}
}

func TestPreviewPathImage(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(imgPath, gradientPNG(40, 20), 0o644); err != nil {
		t.Fatal(err)
	}
	p := PreviewPath(imgPath, "pic.png")
	if p.Kind != PreviewImage || p.Image == nil {
		t.Fatalf("preview kind = %v image=%v", p.Kind, p.Image)
	}
	if p.Size == 0 || p.Mode == "" || p.ModTime.IsZero() {
		t.Errorf("image preview metadata missing: %+v", p)
	}

	// Corrupt .png with image content still decodes via image.Decode.
	weird := filepath.Join(dir, "weird.png")
	if err := os.WriteFile(weird, gradientPNG(16, 16), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := PreviewPath(weird, "weird.png"); p.Kind != PreviewImage {
		t.Errorf("weird = %+v", p)
	}

	// Unsupported extension falls back to text.
	txt := filepath.Join(dir, "data.pngx")
	if err := os.WriteFile(txt, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := PreviewPath(txt, "data.pngx"); p.Kind != PreviewText {
		t.Errorf("non-image ext should be text, got %+v", p)
	}

	// Image-named files that fail to decode fall back to text/binary.
	fake := filepath.Join(dir, "fake.png")
	if err := os.WriteFile(fake, []byte{0, 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	if p := PreviewPath(fake, "fake.png"); p.Kind == PreviewImage {
		t.Errorf("undecodable png should not be image: %+v", p)
	}

	// A transparent-background PNG keeps its Image payload; the terminal
	// layer blends alpha onto the preview background itself.
	transPath := filepath.Join(dir, "trans.png")
	trans := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if x < 8 {
				trans.Set(x, y, color.RGBA{255, 0, 0, 255})
			} // else fully transparent
		}
	}
	var tb bytes.Buffer
	if err := png.Encode(&tb, trans); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transPath, tb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := PreviewPath(transPath, "trans.png"); p.Kind != PreviewImage || p.Image == nil {
		t.Errorf("transparent png preview = %+v", p)
	}
}
