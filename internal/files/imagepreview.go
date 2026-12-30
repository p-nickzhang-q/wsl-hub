package files

import (
	"fmt"
	"image"
	"image/gif"
	"io"
	"os"
	"path/filepath"
	"strings"

	// Blank imports register the stdlib decoders (PNG/JPEG/GIF are in the
	// standard library; image.Decode needs them registered). BMP is not in
	// the stdlib decoder registry — it is handled below via x/image/bmp.
	_ "image/jpeg"
	_ "image/png"

	// BMP and WebP are not in the stdlib; x/image registers them with
	// image.Decode.
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// Image preview caps. Bounded so browsing /mnt/c stays fast and a huge
// image can never blow memory: at most 32 MB of file bytes are read, at
// most 48M decoded pixels, and GIF decoding is capped by frame count.
const (
	// MaxImageBytes caps the file size accepted for image preview.
	MaxImageBytes = 32 * 1024 * 1024
	// MaxImagePixels caps decoded pixels; larger images are rejected so a
	// 200 MP photo on /mnt/c cannot stall the TUI or exhaust memory.
	MaxImagePixels = 48 * 1024 * 1024
	// ImageCharRatio is the terminal cell aspect ratio used when fitting:
	// one character cell is roughly twice as tall as it is wide.
	ImageCharRatio = 2.0
)

// IsImageExt reports whether the file extension names a supported image
// format for terminal preview.
func IsImageExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

// Image is a decoded image ready to be painted as ANSI block art.
type Image struct {
	Img image.Image
	// Animated is the number of frames the source file has (1 for still
	// images, N for animated GIF/WebP). Only the first frame is decoded
	// into Img.
	Animated int
}

// DecodeImage reads and decodes a supported image file. Files larger than
// maxBytes, or whose decoded pixel count exceeds MaxImagePixels, are
// rejected. Animated formats keep only their first frame.
func DecodeImage(path string, maxBytes int64) (*Image, error) {
	if maxBytes <= 0 {
		maxBytes = MaxImageBytes
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("图片超过 %d MB，不做图片预览", maxBytes/(1024*1024))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if strings.EqualFold(filepath.Ext(path), ".gif") {
		// DecodeConfig reads only the logical screen descriptor. Bound the
		// retained frames before DecodeAll decodes every frame.
		cfg, err := gif.DecodeConfig(f)
		if err == nil {
			if exceedsPixelCap(cfg.Width, cfg.Height) {
				return nil, fmt.Errorf("图片超过 %d 万像素，不做图片预览", MaxImagePixels/10000)
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
			g, err := gif.DecodeAll(f)
			if err != nil {
				return nil, err
			}
			if len(g.Image) == 0 {
				return nil, fmt.Errorf("GIF 没有帧")
			}
			return &Image{Img: g.Image[0], Animated: len(g.Image)}, nil
		}
		// Not a readable GIF; image.Decode returns the first frame only.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if exceedsPixelCap(cfg.Width, cfg.Height) {
		return nil, fmt.Errorf("图片超过 %d 万像素，不做图片预览", MaxImagePixels/10000)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return &Image{Img: img, Animated: 1}, nil
}

// exceedsPixelCap reports whether w×h decoded pixels exceed MaxImagePixels.
func exceedsPixelCap(w, h int) bool {
	if w <= 0 || h <= 0 {
		return true
	}
	if int64(w)*int64(h) > MaxImagePixels {
		return true
	}
	return false
}
