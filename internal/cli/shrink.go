package cli

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// The largest image, in pixels, that dk makes. docket.js has the same: WebP has no longer
// side, and some browsers no larger canvas.
const (
	maxImageSide = 16383
	maxImageArea = 1 << 24
)

var errCannotShrink = errors.New("cannot shrink the image")

// shrinkImage makes a JPEG of at most limit bytes from a PNG, JPEG or WebP image. It lowers
// the quality before the size, and the size only as far as the limit needs, so that the text
// of a screenshot stays readable, also of a long one. It refuses a moving image, which would
// lose all but its first frame.
func shrinkImage(data []byte, limit int) ([]byte, error) {
	if isMoving(data) {
		return nil, errCannotShrink
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errCannotShrink
	}
	exif := exifSegment(data)
	b := src.Bounds()
	side := float64(max(b.Dx(), b.Dy()))
	scale := min(1, maxImageSide/side, math.Sqrt(maxImageArea/(float64(b.Dx())*float64(b.Dy()))))
	for side*scale >= 100 {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
		// A JPEG has no transparent parts, so they become white.
		draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
		size := 0
		for _, quality := range []int{90, 75, 60} {
			var out bytes.Buffer
			if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
				return nil, err
			}
			if size = out.Len() + len(exif); size <= limit {
				j := out.Bytes()
				return append(append(append(make([]byte, 0, len(j)+len(exif)), j[:2]...), exif...), j[2:]...), nil
			}
		}
		scale *= min(0.9, math.Sqrt(float64(limit)/float64(size)))
	}
	return nil, errCannotShrink
}

// isMoving tells if an image file has more than one frame, from its data and not its name.
// Each GIF counts as moving.
func isMoving(data []byte) bool {
	switch {
	case bytes.HasPrefix(data, []byte("GIF8")):
		return true
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		// An animated PNG has an acTL chunk before its first image data.
		for i := 8; i+8 <= len(data) && string(data[i+4:i+8]) != "IDAT"; i += 12 + int(binary.BigEndian.Uint32(data[i:])) {
			if string(data[i+4:i+8]) == "acTL" {
				return true
			}
		}
	case len(data) > 20 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WEBPVP8X":
		return data[20]&2 != 0
	}
	return false
}

// exifSegment gives the part of a JPEG file that says how a camera was turned, or nil.
// Go does not turn the picture, so the new file needs this part too.
func exifSegment(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return nil
	}
	for i := 2; i+4 <= len(data) && data[i] == 0xff && data[i+1] != 0xda; {
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if end > len(data) {
			return nil
		}
		if data[i+1] == 0xe1 && bytes.HasPrefix(data[i+4:end], []byte("Exif\x00\x00")) {
			return data[i:end]
		}
		i = end
	}
	return nil
}
