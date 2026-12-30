package subpage

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // registers the JPEG decoder
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// Logo limits: what may be uploaded and how big the stored picture is.
const (
	MaxLogoUpload = 300 << 10 // bytes of the uploaded file
	MaxLogoSide   = 256       // pixels, the longer side after re-encoding
	maxLogoPixels = 4000 * 4000
)

// ErrLogo says the upload is not an acceptable picture.
var ErrLogo = errors.New("subpage: the logo is not an acceptable picture")

// ProcessLogo checks an uploaded picture and returns it re-encoded as PNG.
// The format is decided by the bytes, never by the name or the declared type;
// only PNG, JPEG and WebP pass; the picture is decoded and drawn again, so
// nothing but pixels survives (no metadata, no trailing data, no script).
func ProcessLogo(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > MaxLogoUpload {
		return nil, ErrLogo
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") {
		return nil, ErrLogo
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > maxLogoPixels {
		return nil, ErrLogo
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrLogo
	}
	b := src.Bounds()
	w, h := fit(b.Dx(), b.Dy())
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.NRGBA{}), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst); err != nil {
		return nil, ErrLogo
	}
	return out.Bytes(), nil
}

// fit scales a picture's size down so that neither side exceeds MaxLogoSide.
func fit(w, h int) (int, int) {
	switch {
	case w <= MaxLogoSide && h <= MaxLogoSide:
		return w, h
	case w >= h:
		return MaxLogoSide, max(1, h*MaxLogoSide/w)
	}
	return max(1, w*MaxLogoSide/h), MaxLogoSide
}
