package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
)

//go:embed logo.png
var logoPNG []byte

func decodeLogo() image.Image {
	img, err := png.Decode(bytes.NewReader(logoPNG))
	if err != nil {
		return nil
	}
	return img
}

// scaledOpaqueBGRA 把图像按区域平均缩放到 dstW×dstH，并合成到指定背景色上，
// 返回不透明 BGRA 像素（页面背景是纯色，预先合成后可用普通 BitBlt 绘制，避免依赖 AlphaBlend）。
func scaledOpaqueBGRA(src image.Image, dstW, dstH int, bgR, bgG, bgB byte) []byte {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return nil
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	out := make([]byte, dstW*dstH*4)
	for dy := 0; dy < dstH; dy++ {
		sy0 := dy * sh / dstH
		sy1 := (dy + 1) * sh / dstH
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > sh {
			sy1 = sh
		}
		for dx := 0; dx < dstW; dx++ {
			sx0 := dx * sw / dstW
			sx1 := (dx + 1) * sw / dstW
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > sw {
				sx1 = sw
			}
			var rSum, gSum, bSum, aSum uint64
			var n uint64
			for y := sy0; y < sy1; y++ {
				for x := sx0; x < sx1; x++ {
					r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
					rSum += uint64(r)
					gSum += uint64(g)
					bSum += uint64(bl)
					aSum += uint64(a)
					n++
				}
			}
			if n == 0 {
				continue
			}
			rp := (rSum / n) >> 8
			gp := (gSum / n) >> 8
			bp := (bSum / n) >> 8
			a := (aSum / n) >> 8
			inv := 255 - a
			r := rp + uint64(bgR)*inv/255
			g := gp + uint64(bgG)*inv/255
			bl := bp + uint64(bgB)*inv/255
			if r > 255 {
				r = 255
			}
			if g > 255 {
				g = 255
			}
			if bl > 255 {
				bl = 255
			}
			i := (dy*dstW + dx) * 4
			out[i+0] = byte(bl)
			out[i+1] = byte(g)
			out[i+2] = byte(r)
			out[i+3] = 255
		}
	}
	return out
}
