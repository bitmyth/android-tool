package adb

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MediaItem 是一张照片（或视频）的元信息。
type MediaItem struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Bucket string `json:"bucket"` // 所在相册目录名
	Ext    string `json:"ext"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
}

// 扫描的照片目录（可在此追加）。
var photoRoots = []string{
	"/sdcard/DCIM",
	"/sdcard/Pictures",
	"/sdcard/Screenshots",
	"/sdcard/Download",
}

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	".bmp": true, ".heic": true, ".heif": true, ".dng": true,
}

// IsPhotoPath 判断路径是否位于照片扫描目录内且是图片文件。
func IsPhotoPath(p string) bool {
	// 先归一化，防止 /sdcard/DCIM/../../xxx 这类越权路径
	p = path.Clean(strings.TrimSpace(p))
	if !strings.HasPrefix(p, "/") || !imageExts[strings.ToLower(path.Ext(p))] {
		return false
	}
	for _, root := range photoRoots {
		if strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// MediaStore 缓存照片列表，避免每次翻页都重新扫描手机。
type MediaStore struct {
	adb     *ADB
	mu      sync.Mutex
	items   []MediaItem
	at      time.Time
	err     error
	loading bool
	gen     int // 换设备时自增，丢弃上一台手机的扫描结果
}

// NewMediaStore 创建照片索引缓存，默认 10 分钟过期。
func NewMediaStore(a *ADB) *MediaStore { return &MediaStore{adb: a} }

const mediaTTL = 10 * time.Minute

// Photos 返回照片列表（按时间倒序）。
// fresh 为 true 表示本次真正扫描了设备；false 表示命中缓存或仍在扫描中。
func (m *MediaStore) Photos(ctx context.Context, refresh bool) (items []MediaItem, fresh bool, err error) {
	m.mu.Lock()
	if !refresh && len(m.items) > 0 && time.Since(m.at) < mediaTTL {
		items := m.items
		m.mu.Unlock()
		return items, false, nil
	}
	if m.loading {
		cached := m.items
		m.mu.Unlock()
		return cached, false, nil
	}
	m.loading = true
	gen := m.gen
	m.mu.Unlock()

	scanned, err := m.scan(ctx)

	m.mu.Lock()
	m.loading = false
	if gen != m.gen {
		// 扫描期间换了设备，这份结果属于旧手机，直接丢掉
		cached := m.items
		m.mu.Unlock()
		return cached, true, nil
	}
	if err == nil {
		m.items = scanned
		m.at = time.Now()
		m.err = nil
	} else {
		m.err = err
	}
	cached := m.items
	m.mu.Unlock()
	return cached, true, err
}

// Reset 清空缓存。切换设备后必须调用，否则会拿到上一台手机的照片列表。
func (m *MediaStore) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gen++
	m.items = nil
	m.at = time.Time{}
	m.err = nil
}

// Busy 表示正在扫描设备。
func (m *MediaStore) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loading
}

// Cached 返回缓存的照片（可能为空）。
func (m *MediaStore) Cached() []MediaItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.items
}

// Item 在缓存中查找一张照片。
func (m *MediaStore) Item(path string) (MediaItem, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.Path == path {
			return it, true
		}
	}
	return MediaItem{}, false
}

// Forget 从缓存索引里移除已删除的照片，避免再出现在列表与统计中。
func (m *MediaStore) Forget(paths []string) {
	if len(paths) == 0 {
		return
	}
	gone := make(map[string]bool, len(paths))
	for _, p := range paths {
		gone[p] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.items[:0]
	for _, it := range m.items {
		if !gone[it.Path] {
			kept = append(kept, it)
		}
	}
	m.items = kept
}

// scan 在手机上遍历目录并取文件大小与修改时间。
func (m *MediaStore) scan(ctx context.Context) ([]MediaItem, error) {
	var mu sync.Mutex
	var items []MediaItem
	var firstErr error
	var wg sync.WaitGroup

	for _, root := range photoRoots {
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			cmd := "find " + shq(dir) + " -type f -exec stat -c '%s|%Y|%n' {} + 2>/dev/null"
			out, err := m.adb.Shell(ctx, cmd)
			if err != nil && strings.TrimSpace(out) == "" {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			var local []MediaItem
			for _, line := range strings.Split(out, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				parts := strings.SplitN(line, "|", 3)
				if len(parts) != 3 {
					continue
				}
				p := parts[2]
				ext := strings.ToLower(path.Ext(p))
				if !imageExts[ext] || shouldSkip(p) {
					continue
				}
				size, _ := strconv.ParseInt(parts[0], 10, 64)
				mtime, _ := strconv.ParseInt(parts[1], 10, 64)
				local = append(local, MediaItem{
					Path:   p,
					Name:   path.Base(p),
					Bucket: bucketOf(p),
					Ext:    ext,
					Size:   size,
					Mtime:  mtime,
				})
			}
			mu.Lock()
			items = append(items, local...)
			mu.Unlock()
		}(root)
	}
	wg.Wait()

	if len(items) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, nil
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Mtime != items[j].Mtime {
			return items[i].Mtime > items[j].Mtime
		}
		return items[i].Path < items[j].Path
	})
	return items, nil
}

// shouldSkip 过滤隐藏目录、回收站与应用缓存，避免把缩略图和缓存图当成相册照片。
func shouldSkip(p string) bool {
	segments := strings.Split(strings.Trim(p, "/"), "/")
	for _, seg := range segments {
		if len(seg) > 1 && seg[0] == '.' {
			return true
		}
	}
	if strings.Contains(p, "/Android/data/") || strings.Contains(p, "/Android/obb/") {
		return true
	}
	return false
}

// bucketOf 取相册名：DCIM/Camera/xxx.jpg -> Camera
func bucketOf(p string) string {
	dir := path.Dir(p)
	base := path.Base(dir)
	if base == "DCIM" || base == "sdcard" || base == "Pictures" || base == "Download" || base == "Screenshots" {
		return "其他"
	}
	if strings.HasPrefix(base, ".") {
		return "隐藏目录"
	}
	return base
}

// Buckets 统计相册分布。
type Bucket struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// GroupBuckets 按相册聚合数量，按数量倒序。
func GroupBuckets(items []MediaItem) []Bucket {
	count := map[string]int{}
	for _, it := range items {
		count[it.Bucket]++
	}
	list := make([]Bucket, 0, len(count))
	for k, v := range count {
		list = append(list, Bucket{Name: k, Count: v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].Name < list[j].Name
	})
	return list
}
