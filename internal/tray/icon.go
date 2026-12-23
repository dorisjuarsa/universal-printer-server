package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// generateIconPNG creates a clean 32x32 printer icon as PNG bytes in memory.
// Windows CreateIconFromResourceEx natively decodes PNG icons on Vista+.
func generateIconPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	blue := color.NRGBA{R: 37, G: 99, B: 235, A: 255}      // #2563EB
	darkBlue := color.NRGBA{R: 29, G: 78, B: 216, A: 255}  // #1D4ED8
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	slate := color.NRGBA{R: 226, G: 232, B: 240, A: 255}
	green := color.NRGBA{R: 34, G: 197, B: 94, A: 255}     // status LED

	fillRect := func(x0, y0, x1, y1 int, c color.NRGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if x >= 0 && x < size && y >= 0 && y < size {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}

	// Rounded blue badge background
	fillRect(2, 2, 30, 30, blue)
	fillRect(2, 2, 3, 3, color.NRGBA{})
	fillRect(29, 2, 30, 3, color.NRGBA{})
	fillRect(2, 29, 3, 30, color.NRGBA{})
	fillRect(29, 29, 30, 30, color.NRGBA{})

	// Top paper tray
	fillRect(10, 6, 22, 12, white)
	// Printer body
	fillRect(6, 11, 26, 21, white)
	fillRect(7, 12, 25, 19, darkBlue)
	// Status green LED
	fillRect(21, 14, 24, 17, green)
	// Output paper sheet with print lines
	fillRect(10, 18, 22, 27, white)
	fillRect(12, 20, 20, 21, slate)
	fillRect(12, 22, 19, 23, slate)
	fillRect(12, 24, 17, 25, slate)

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
