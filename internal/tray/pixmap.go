package tray

import "image"

// ImageToPixmaps converts an image to SNI ARGB32 pixmaps (big-endian ARGB).
func ImageToPixmaps(img image.Image) []Pixmap {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	data := make([]byte, 0, w*h*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			data = append(data,
				byte(a>>8),  // A
				byte(r>>8),  // R
				byte(g>>8),  // G
				byte(bl>>8), // B
			)
		}
	}
	return []Pixmap{{Width: int32(w), Height: int32(h), Data: data}}
}

// iconPixmaps renders the icon in the sizes panels use. The full-size image
// would be copied over the bus on every request and kept in memory.
func iconPixmaps(img image.Image) []Pixmap {
	if img == nil {
		return nil
	}
	if b := img.Bounds(); b.Dx() <= 48 && b.Dy() <= 48 {
		return ImageToPixmaps(img)
	}
	var out []Pixmap
	for _, size := range []int{22, 32, 48} {
		out = append(out, shrink(img, size))
	}
	return out
}

// shrink scales the image down to size×size, averaging the covered pixels.
func shrink(img image.Image, size int) Pixmap {
	b := img.Bounds()
	data := make([]byte, 0, size*size*4)
	for y := range size {
		y0, y1 := b.Min.Y+y*b.Dy()/size, b.Min.Y+(y+1)*b.Dy()/size
		for x := range size {
			x0, x1 := b.Min.X+x*b.Dx()/size, b.Min.X+(x+1)*b.Dx()/size
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := img.At(sx, sy).RGBA() // premultiplied, so averaging is correct
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			n = max(n, 1)
			data = append(data, byte(a/n>>8), byte(r/n>>8), byte(g/n>>8), byte(bl/n>>8))
		}
	}
	return Pixmap{Width: int32(size), Height: int32(size), Data: data}
}
