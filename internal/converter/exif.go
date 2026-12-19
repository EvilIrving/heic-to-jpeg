package converter

import (
	"encoding/binary"
	"image"
	"image/draw"
)

// ReadJPEGOrientation extracts the EXIF orientation tag (1..8) from JPEG bytes.
// Returns 1 (normal) if no valid EXIF orientation is found.
func ReadJPEGOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}

	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			return 1
		}
		marker := data[pos]
		pos++

		// SOS or EOI marks end of metadata segments.
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return 1
		}
		segData := data[pos+2 : pos+segLen]
		pos += segLen

		if marker == 0xE1 && len(segData) >= 14 && string(segData[:6]) == "Exif\x00\x00" {
			return parseTIFFOrientation(segData[6:])
		}
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifdOffset := int(order.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}
	numEntries := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entryPos := ifdOffset + 2
	for i := 0; i < numEntries; i++ {
		if entryPos+12 > len(tiff) {
			break
		}
		tag := order.Uint16(tiff[entryPos : entryPos+2])
		if tag == 0x0112 {
			typ := order.Uint16(tiff[entryPos+2 : entryPos+4])
			count := order.Uint32(tiff[entryPos+4 : entryPos+8])
			if typ == 3 && count >= 1 {
				val := int(order.Uint16(tiff[entryPos+8 : entryPos+10]))
				if val >= 1 && val <= 8 {
					return val
				}
			}
			return 1
		}
		entryPos += 12
	}
	return 1
}

// ApplyOrientation transforms img into upright pixel coordinates according to EXIF orientation (1..8).
func ApplyOrientation(img image.Image, orientation int) image.Image {
	if img == nil || orientation <= 1 || orientation > 8 {
		return img
	}
	src := toRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w == 0 || h == 0 {
		return src
	}

	var dstW, dstH int
	switch orientation {
	case 5, 6, 7, 8:
		dstW, dstH = h, w
	default:
		dstW, dstH = w, h
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2: // Mirror horizontal
				dx, dy = w-1-x, y
			case 3: // Rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // Mirror vertical
				dx, dy = x, h-1-y
			case 5: // Mirror horizontal + rotate 270 CW (transpose)
				dx, dy = y, x
			case 6: // Rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // Mirror horizontal + rotate 90 CW (transverse)
				dx, dy = h-1-y, w-1-x
			case 8: // Rotate 270 CW
				dx, dy = y, w-1-x
			}
			si := y*src.Stride + x*4
			di := dy*dst.Stride + dx*4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}
