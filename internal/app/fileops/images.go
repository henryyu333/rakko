package fileops

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/photo"
	"rakko/internal/store"
)

// goDecodable are the picture extensions decodeThumb reads with Go's
// decoders; every other picture in imageExts goes through ImageIO.
var goDecodable = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true}

// ThumbnailRevision is the mounted thumbnails' revision signal: it moves
// when a decode lands, a discarded decode finishes, or a cached thumbnail
// is invalidated, so each tile and clipboard row re-reads its own picture.
func (f *Feature) ThumbnailRevision() int {
	if f == nil {
		return 0
	}
	f.ensureSignals()
	return f.thumbRev.Get()
}

func (f *Feature) publishThumbnails() {
	if f == nil {
		return
	}
	f.ensureSignals()
	f.thumbRev.Set(f.thumbRev.Peek() + 1)
}

func (f *Feature) Thumbnail(item store.Item) *ui.Bitmap {
	if item.Kind == store.KindText || item.Missing {
		return nil
	}
	if b, ok := f.thumbnails[item.ID]; ok {
		return b
	}
	if !f.host.HasWindow() || f.thumbPending[item.ID] {
		return nil
	}
	// 并发解码上限 2：名额满则留待完成回调触发的重绘再试，
	// 不排队、不另起后台 goroutine；先看名额再扫 Store，避免排队项在每次完成时遍历全库。
	if f.thumbActive >= photo.MaxConcurrentThumbs {
		return nil
	}
	if s := f.host.Store(); s != nil {
		present := false
		for _, current := range s.Items {
			if current.ID == item.ID {
				present = true
				break
			}
		}
		if !present {
			return nil
		}
	}
	f.thumbActive++
	f.thumbPending[item.ID] = true
	go func() {
		var b *ui.Bitmap
		ext := strings.ToLower(filepath.Ext(item.Path))
		picture := item.Kind == store.KindImage || filekind.ImageExts[ext]
		if goDecodable[ext] || item.Kind == store.KindImage {
			if img := photo.DecodeThumb(item.Path); img != nil {
				b = ui.NewBitmap(img)
			}
		}
		// HEIC, TIFF, AVIF and pictures too large for decodeThumb: ImageIO
		// decodes them downscaled and upright.
		if b == nil && picture {
			if img, err := f.seams.Thumbnail(item.Path, photo.ThumbPx); err == nil {
				b = ui.NewBitmap(img)
			}
		}
		f.host.UpdatePanel(func() {
			f.thumbActive--
			if f.host.Quitting() {
				return
			}
			delete(f.thumbPending, item.ID)
			// invalidateThumbnail 标记的在途结果直接丢弃，由重绘按上限重新解码。
			if f.thumbDiscard[item.ID] {
				delete(f.thumbDiscard, item.ID)
				f.publishThumbnails()
				return
			}
			// 已删除的项不取 Finder 图标、不把缓存重新放回来。
			if f.host.Store() != nil {
				for _, current := range f.host.Store().Items {
					if current.ID == item.ID {
						if b == nil {
							if icon := f.seams.FileIcon(item.Path, 40); len(icon) > 0 {
								b, _ = ui.DecodeBitmap(icon)
							}
						}
						f.thumbnails[item.ID] = b
						break
					}
				}
			}
			f.publishThumbnails()
		})
	}()
	return nil
}

// invalidateThumbnail 丢弃缓存的缩略图；若解码仍在进行，标记其结果
// 在完成回调中丢弃而不写回缓存，由随后的重绘按并发上限重新解码。
func (f *Feature) InvalidateThumbnail(id string) {
	_, cached := f.thumbnails[id]
	if cached {
		delete(f.thumbnails, id)
	}
	discard := false
	if f.thumbPending[id] && !f.thumbDiscard[id] {
		if f.thumbDiscard == nil {
			f.thumbDiscard = make(map[string]bool)
		}
		f.thumbDiscard[id] = true
		discard = true
	}
	if cached || discard {
		f.publishThumbnails()
	}
}

// dropStaleThumbnails discards cached thumbnails of items no longer
// stored; a decode still in flight for such an item is marked stale too,
// so its result is dropped by the completion callback instead of writing
// back a thumbnail for a removed row.
func (f *Feature) DropStaleThumbnails() {
	s := f.host.Store()
	if s == nil {
		return
	}
	present := make(map[string]bool, len(s.Items))
	for _, it := range s.Items {
		present[it.ID] = true
	}
	for id := range f.thumbnails {
		if !present[id] {
			f.InvalidateThumbnail(id)
		}
	}
	for id := range f.thumbPending {
		if !present[id] {
			f.InvalidateThumbnail(id)
		}
	}
}
