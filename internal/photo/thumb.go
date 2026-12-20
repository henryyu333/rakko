package photo

// One picture file decoded into a small, upright thumbnail. The tray, the
// drop zone, search results and the file operations all read the same
// thumbnail.

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ThumbPx is a thumbnail's longer side in pixels.
const ThumbPx = 80

// MaxConcurrentThumbs 限制同时在后台解码的缩略图数，避免多张大图同时解码。
// The tray, the drop zone and the file operations each cap their own
// decoding at this many; the constant only keeps the caps equal.
const MaxConcurrentThumbs = 2

// DecodeThumb 解码图片文件、按最长边 ThumbPx 降采样，并按 JPEG EXIF
// Orientation 把缩略图摆正；失败返回 nil。
// 尺寸检查通过后才完整解码；后台降采样，不把原图常驻 GPU；
// 方向修正作用在降采样后的小图上，不生成全尺寸方向副本。
func DecodeThumb(path string) *image.NRGBA {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	orientation := Orientation(f)
	if _, err = f.Seek(0, 0); err != nil {
		return nil
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return nil
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	w, h := cfg.Width, cfg.Height
	if w >= h {
		h = max(1, h*ThumbPx/w)
		w = ThumbPx
	} else {
		w = max(1, w*ThumbPx/h)
		h = ThumbPx
	}
	thumb := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
	return Orient(thumb, orientation)
}
