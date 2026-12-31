// Package imgproc holds the image operations shared by detectors.
package imgproc

import (
	"image"
	"image/color"
)

func luma(r, g, b uint32) uint8 {
	return uint8((19595*r + 38470*g + 7471*b + 1<<15) >> 16)
}

// overWhite converts a premultiplied 16-bit color to gray on a white page.
func overWhite(c color.Color) uint8 {
	r, g, b, a := c.RGBA()
	w := 0xffff - a
	return luma((r+w)>>8, (g+w)>>8, (b+w)>>8)
}

// ToGray converts img to 8-bit gray with its origin at (0, 0). Transparent
// areas become white.
func ToGray(img image.Image) *image.Gray {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewGray(image.Rect(0, 0, w, h))
	row := func(y int) []uint8 { return out.Pix[y*out.Stride : y*out.Stride+w] }
	switch m := img.(type) {
	case *image.Gray:
		for y := range h {
			copy(row(y), m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):])
		}
	case *image.YCbCr:
		for y := range h {
			copy(row(y), m.Y[m.YOffset(b.Min.X, b.Min.Y+y):])
		}
	case *image.RGBA:
		for y := range h {
			s := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x, d := 0, row(y); x < w; x++ {
				p := s[4*x : 4*x+4 : 4*x+4]
				bg := 255 - uint32(p[3])
				d[x] = luma(uint32(p[0])+bg, uint32(p[1])+bg, uint32(p[2])+bg)
			}
		}
	case *image.NRGBA:
		for y := range h {
			s := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x, d := 0, row(y); x < w; x++ {
				p := s[4*x : 4*x+4 : 4*x+4]
				v := uint32(luma(uint32(p[0]), uint32(p[1]), uint32(p[2])))
				a := uint32(p[3])
				d[x] = uint8((v*a + 255*(255-a) + 127) / 255)
			}
		}
	case *image.Paletted:
		var lut [256]uint8
		for i, c := range m.Palette {
			lut[i] = overWhite(c)
		}
		for y := range h {
			s := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x, d := 0, row(y); x < w; x++ {
				d[x] = lut[s[x]]
			}
		}
	default:
		for y := range h {
			for x, d := 0, row(y); x < w; x++ {
				d[x] = overWhite(img.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return out
}
