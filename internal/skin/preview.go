package skin

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// RenderPreview draws a front-facing block character from a 64x64 skin.
// It intentionally uses only the front faces plus overlays, so it resembles
// the in-game character rather than showing the raw UV atlas.
func RenderPreview(data []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	if bounds.Dx() != 64 || bounds.Dy() != 64 {
		return nil, fmt.Errorf("preview requires 64x64 skin, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	drawImage(src, img)
	out := image.NewRGBA(image.Rect(0, 0, 160, 240))
	// head, body, arms, legs; leave small gaps so limbs read separately.
	blit(out, src, image.Rect(8, 8, 16, 16), 48, 16, 8)
	blit(out, src, image.Rect(20, 20, 28, 32), 48, 80, 8)
	blit(out, src, image.Rect(44, 20, 48, 32), 8, 80, 8)
	blit(out, src, image.Rect(36, 52, 40, 64), 120, 80, 8)
	blit(out, src, image.Rect(4, 20, 8, 32), 40, 176, 8)
	blit(out, src, image.Rect(20, 52, 24, 64), 88, 176, 8)
	// overlay layers (hat, jacket, sleeves, pants) when present.
	blit(out, src, image.Rect(40, 8, 48, 16), 48, 16, 8)
	blit(out, src, image.Rect(20, 36, 28, 48), 48, 80, 8)
	blit(out, src, image.Rect(44, 36, 48, 48), 8, 80, 8)
	blit(out, src, image.Rect(52, 52, 56, 64), 120, 80, 8)
	blit(out, src, image.Rect(4, 36, 8, 48), 40, 176, 8)
	blit(out, src, image.Rect(4, 52, 8, 64), 88, 176, 8)
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawImage(dst *image.RGBA, src image.Image) {
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			dst.Set(x, y, src.At(x, y))
		}
	}
}

func blit(dst *image.RGBA, src *image.RGBA, rect image.Rectangle, dx, dy, scale int) {
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			c := src.RGBAAt(rect.Min.X+x, rect.Min.Y+y)
			if c.A == 0 {
				continue
			}
			for sy := 0; sy < scale; sy++ {
				for sx := 0; sx < scale; sx++ {
					px, py := dx+x*scale+sx, dy+y*scale+sy
					if px < 0 || py < 0 || px >= dst.Bounds().Dx() || py >= dst.Bounds().Dy() {
						continue
					}
					blend(dst, px, py, c)
				}
			}
		}
	}
}

func blend(dst *image.RGBA, x, y int, src color.RGBA) {
	d := dst.RGBAAt(x, y)
	sa := float64(src.A) / 255
	da := float64(d.A) / 255
	outA := sa + da*(1-sa)
	if outA == 0 {
		dst.SetRGBA(x, y, color.RGBA{})
		return
	}
	r := (float64(src.R)*sa + float64(d.R)*da*(1-sa)) / outA
	g := (float64(src.G)*sa + float64(d.G)*da*(1-sa)) / outA
	b := (float64(src.B)*sa + float64(d.B)*da*(1-sa)) / outA
	dst.SetRGBA(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), uint8(outA * 255)})
}
