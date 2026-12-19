package converter

import (
	"image"
	"math"
)

// ResizeToFit proportionally downscales img so its longest side does not exceed maxDim.
// If maxDim <= 0 or the image already fits, it returns the image as *image.RGBA without upscaling.
func ResizeToFit(img image.Image, maxDim int) *image.RGBA {
	src := toRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if maxDim <= 0 || w == 0 || h == 0 || (w <= maxDim && h <= maxDim) {
		return src
	}

	var dstW, dstH int
	if w >= h {
		dstW = maxDim
		dstH = max(1, int(math.Round(float64(h)*float64(maxDim)/float64(w))))
	} else {
		dstH = maxDim
		dstW = max(1, int(math.Round(float64(w)*float64(maxDim)/float64(h))))
	}
	return scaleBoxBilinear(src, dstW, dstH)
}

// scaleBoxBilinear uses area averaging when downscaling > 2x to prevent aliasing,
// and bilinear interpolation otherwise.
func scaleBoxBilinear(src *image.RGBA, dstW, dstH int) *image.RGBA {
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)

	if scaleX >= 2.0 || scaleY >= 2.0 {
		for y := 0; y < dstH; y++ {
			y0 := int(math.Floor(float64(y) * scaleY))
			y1 := int(math.Ceil(float64(y+1) * scaleY))
			if y1 > srcH {
				y1 = srcH
			}
			if y1 <= y0 {
				y1 = min(srcH, y0+1)
			}
			for x := 0; x < dstW; x++ {
				x0 := int(math.Floor(float64(x) * scaleX))
				x1 := int(math.Ceil(float64(x+1) * scaleX))
				if x1 > srcW {
					x1 = srcW
				}
				if x1 <= x0 {
					x1 = min(srcW, x0+1)
				}
				var rSum, gSum, bSum, aSum uint64
				var count uint64
				for sy := y0; sy < y1; sy++ {
					row := sy * src.Stride
					for sx := x0; sx < x1; sx++ {
						off := row + sx*4
						rSum += uint64(src.Pix[off])
						gSum += uint64(src.Pix[off+1])
						bSum += uint64(src.Pix[off+2])
						aSum += uint64(src.Pix[off+3])
						count++
					}
				}
				di := y*dst.Stride + x*4
				dst.Pix[di] = uint8(rSum / count)
				dst.Pix[di+1] = uint8(gSum / count)
				dst.Pix[di+2] = uint8(bSum / count)
				dst.Pix[di+3] = uint8(aSum / count)
			}
		}
		return dst
	}

	for y := 0; y < dstH; y++ {
		fy := (float64(y)+0.5)*scaleY - 0.5
		if fy < 0 {
			fy = 0
		}
		y0 := int(math.Floor(fy))
		y1 := min(srcH-1, y0+1)
		wy := fy - float64(y0)

		for x := 0; x < dstW; x++ {
			fx := (float64(x)+0.5)*scaleX - 0.5
			if fx < 0 {
				fx = 0
			}
			x0 := int(math.Floor(fx))
			x1 := min(srcW-1, x0+1)
			wx := fx - float64(x0)

			i00 := y0*src.Stride + x0*4
			i10 := y0*src.Stride + x1*4
			i01 := y1*src.Stride + x0*4
			i11 := y1*src.Stride + x1*4

			di := y*dst.Stride + x*4
			for c := 0; c < 4; c++ {
				top := float64(src.Pix[i00+c])*(1-wx) + float64(src.Pix[i10+c])*wx
				bot := float64(src.Pix[i01+c])*(1-wx) + float64(src.Pix[i11+c])*wx
				val := top*(1-wy) + bot*wy
				dst.Pix[di+c] = uint8(math.Round(val))
			}
		}
	}
	return dst
}
