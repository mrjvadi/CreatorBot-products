package subpage

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func pngOf(w, h int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		m.Set(x, 0, color.RGBA{200, 10, 10, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

func TestLogoAccepts(t *testing.T) {
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 40, 20)), nil)
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	for name, in := range map[string][]byte{"png": pngOf(600, 300), "jpeg": jb.Bytes(), "webp": webp} {
		out, err := ProcessLogo(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || format != "png" || cfg.Width > MaxLogoSide || cfg.Height > MaxLogoSide {
			t.Errorf("%s: out %v %s %v", name, cfg, format, err)
		}
	}
	out, _ := ProcessLogo(pngOf(600, 300))
	if cfg, _, _ := image.DecodeConfig(bytes.NewReader(out)); cfg.Width != 256 || cfg.Height != 128 {
		t.Errorf("scaled to %v", cfg)
	}
}

func TestLogoRefuses(t *testing.T) {
	var g bytes.Buffer
	_ = gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White}), nil)
	big := append(pngOf(10, 10), make([]byte, MaxLogoUpload)...)
	// valid PNG header, wrong body
	broken := append([]byte{}, pngOf(50, 50)[:60]...)
	for name, in := range map[string][]byte{
		"empty": nil, "gif": g.Bytes(), "svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>1</script></svg>`),
		"text": []byte("hello"), "too big": big, "truncated": broken, "html as png": []byte("<html>\x89PNG</html>"),
	} {
		if _, err := ProcessLogo(in); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestLogoDropsTrailingData(t *testing.T) {
	in := append(pngOf(20, 20), []byte("<script>alert(1)</script>")...)
	out, err := ProcessLogo(in)
	if err != nil || bytes.Contains(out, []byte("script")) {
		t.Fatalf("err=%v", err)
	}
}
