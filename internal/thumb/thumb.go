// Package thumb 负责生成并缓存缩略图。
package thumb

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
)

// Cache 把缩略图缓存到本地目录，key 一般是远端路径 + 版本号。
type Cache struct {
	Dir string
}

// New 创建缓存。
func New(dir string) *Cache { return &Cache{Dir: dir} }

func (c *Cache) file(key string) string {
	sum := sha1.Sum([]byte(key))
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:])+".jpg")
}

// Get 读取缓存。
func (c *Cache) Get(key string) ([]byte, bool) {
	b, err := os.ReadFile(c.file(key))
	if err != nil {
		return nil, false
	}
	return b, true
}

// Put 写入缓存。
func (c *Cache) Put(key string, data []byte) {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(c.file(key), data, 0o644)
}

// Remove 删除某个 key 的缓存（照片被删除时清理缩略图）。
func (c *Cache) Remove(key string) {
	_ = os.Remove(c.file(key))
}

// Resize 把图片等比缩放到宽度 maxW 并编码为 JPEG。
func Resize(src image.Image, maxW, quality int) ([]byte, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errInvalid
	}
	if w <= maxW {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	dw := maxW
	dh := int(float64(h) * float64(maxW) / float64(w))
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))

	for y := 0; y < dh; y++ {
		sy0 := b.Min.Y + y*h/dh
		sy1 := b.Min.Y + (y+1)*h/dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < dw; x++ {
			sx0 := b.Min.X + x*w/dw
			sx1 := b.Min.X + (x+1)*w/dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var r, g, bl, al uint64
			var n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r += uint64(cr)
					g += uint64(cg)
					bl += uint64(cb)
					al += uint64(ca)
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.Set(x, y, color.RGBA{
				R: uint8(r / n >> 8),
				G: uint8(g / n >> 8),
				B: uint8(bl / n >> 8),
				A: uint8(al / n >> 8),
			})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type invalidError struct{}

func (invalidError) Error() string { return "图片尺寸无效" }

var errInvalid = invalidError{}
