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

// VideoItem 是一个视频文件（元信息来自手机媒体库，扫描失败时回退到文件系统）。
type VideoItem struct {
	ID       int64  `json:"id"`       // 媒体库 _id，用于按 id 定位
	Path     string `json:"path"`     // 手机上的绝对路径
	Name     string `json:"name"`     // 文件名
	Bucket   string `json:"bucket"`   // 所在目录（相册）名
	Ext      string `json:"ext"`      // 小写扩展名，含点
	Size     int64  `json:"size"`     // 字节
	Mtime    int64  `json:"mtime"`    // 修改时间（秒）
	Duration int64  `json:"duration"` // 时长（毫秒），未知为 0
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

var videoExts = map[string]bool{
	".mp4": true, ".m4v": true, ".mov": true, ".3gp": true, ".3gpp": true,
	".mkv": true, ".webm": true, ".avi": true, ".ts": true, ".flv": true, ".wmv": true,
}

// IsVideoPath 判断路径是否是受支持的视频文件。
func IsVideoPath(p string) bool {
	p = path.Clean(strings.TrimSpace(p))
	if !strings.HasPrefix(p, "/") {
		return false
	}
	return videoExts[strings.ToLower(path.Ext(p))]
}

// VideoDeletable 判断一个视频文件是否允许在界面上删除：
// 必须是视频，且不能落在隐藏目录、Android/data、Android/obb 这类应用私有或系统目录。
func VideoDeletable(p string) bool {
	p = path.Clean(strings.TrimSpace(p))
	if !IsVideoPath(p) {
		return false
	}
	if strings.Contains(p, "/Android/data/") || strings.Contains(p, "/Android/obb/") {
		return false
	}
	return !shouldSkip(p)
}

// VideoBucket 是一个视频分组。
type VideoBucket struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// GroupVideoBuckets 按目录归类，数量多的排前面。
func GroupVideoBuckets(items []VideoItem) []VideoBucket {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Bucket]++
	}
	list := make([]VideoBucket, 0, len(counts))
	for name, n := range counts {
		list = append(list, VideoBucket{Name: name, Count: n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].Name < list[j].Name
	})
	return list
}

// VideoStore 缓存视频列表，避免每翻一页都重新查一次媒体库（查询要好几秒）。
type VideoStore struct {
	adb     *ADB
	mu      sync.Mutex
	items   []VideoItem
	at      time.Time
	err     error
	loading bool
	gen     int
}

// NewVideoStore 创建视频索引缓存。
func NewVideoStore(a *ADB) *VideoStore { return &VideoStore{adb: a} }

const videoTTL = 10 * time.Minute

// Videos 返回视频列表（按修改时间倒序）。
func (v *VideoStore) Videos(ctx context.Context, refresh bool) (items []VideoItem, fresh bool, err error) {
	v.mu.Lock()
	if !refresh && len(v.items) > 0 && time.Since(v.at) < videoTTL {
		items := v.items
		v.mu.Unlock()
		return items, false, nil
	}
	if v.loading {
		cached := v.items
		v.mu.Unlock()
		return cached, false, nil
	}
	v.loading = true
	gen := v.gen
	v.mu.Unlock()

	scanned, err := v.scan(ctx)

	v.mu.Lock()
	v.loading = false
	if gen != v.gen {
		cached := v.items
		v.mu.Unlock()
		return cached, true, nil
	}
	if err == nil {
		v.items = scanned
		v.at = time.Now()
		v.err = nil
	} else {
		v.err = err
	}
	cached := v.items
	v.mu.Unlock()
	return cached, true, err
}

// Busy 表示正在扫描。
func (v *VideoStore) Busy() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.loading
}

// Cached 返回缓存的视频列表（可能为空）。
func (v *VideoStore) Cached() []VideoItem {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.items
}

// Item 按路径或 id 查一个视频。
func (v *VideoStore) Item(p string, id int64) (VideoItem, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, it := range v.items {
		if id > 0 && it.ID == id {
			return it, true
		}
		if id == 0 && it.Path == p {
			return it, true
		}
	}
	return VideoItem{}, false
}

// Reset 清空缓存（换设备时必须调用）。
func (v *VideoStore) Reset() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.gen++
	v.items = nil
	v.at = time.Time{}
	v.err = nil
}

// Forget 移除已删除的视频。
func (v *VideoStore) Forget(paths []string) {
	if len(paths) == 0 {
		return
	}
	gone := make(map[string]bool, len(paths))
	for _, p := range paths {
		gone[p] = true
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	kept := v.items[:0]
	for _, it := range v.items {
		if !gone[it.Path] {
			kept = append(kept, it)
		}
	}
	v.items = kept
}

// scan 查手机媒体库；媒体库查不到时回退到目录扫描。
func (v *VideoStore) scan(ctx context.Context) ([]VideoItem, error) {
	cmd := "content query --uri content://media/external/video/media " +
		"--projection _id:_data:duration:width:height:_size:date_modified:bucket_display_name 2>/dev/null"
	out, err := v.adb.Shell(ctx, cmd)
	if items := parseVideoRows(out); len(items) > 0 {
		return items, nil
	}
	// 媒体库为空或不可用（老系统 / 关闭了媒体服务），退回按目录扫文件
	items, ferr := v.scanFS(ctx)
	if len(items) > 0 {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, ferr
}

// parseVideoRows 解析 `content query` 的输出：
// Row: 0 _data=/storage/emulated/0/DCIM/Camera/a.mp4, duration=5442, _size=8576045, ...
func parseVideoRows(out string) []VideoItem {
	var items []VideoItem
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Row:") {
			continue
		}
		// 去掉 "Row:" 和后面的行号，剩下 "k=v, k=v, ..."
		rest := strings.TrimSpace(strings.TrimPrefix(line, "Row:"))
		if i := strings.Index(rest, " "); i >= 0 {
			rest = rest[i+1:]
		}
		kv := map[string]string{}
		for _, f := range strings.Split(rest, ", ") {
			k, val, ok := strings.Cut(f, "=")
			if !ok {
				continue
			}
			kv[strings.TrimSpace(k)] = strings.TrimSpace(val)
		}
		p := kv["_data"]
		if p == "" || !IsVideoPath(p) {
			continue
		}
		id, _ := strconv.ParseInt(kv["_id"], 10, 64)
		size, _ := strconv.ParseInt(kv["_size"], 10, 64)
		mtime, _ := strconv.ParseInt(kv["date_modified"], 10, 64)
		dur, _ := strconv.ParseInt(kv["duration"], 10, 64)
		w, _ := strconv.Atoi(kv["width"])
		h, _ := strconv.Atoi(kv["height"])
		items = append(items, VideoItem{
			ID:       id,
			Path:     simplifyPath(p),
			Name:     path.Base(p),
			Bucket:   videoBucket(p, kv["bucket_display_name"]),
			Ext:      strings.ToLower(path.Ext(p)),
			Size:     size,
			Mtime:    mtime,
			Duration: dur,
			Width:    w,
			Height:   h,
		})
	}
	sortVideos(items)
	return items
}

// simplifyPath 把 /storage/emulated/0/... 换成 /sdcard/...，其余保持原样。
func simplifyPath(p string) string {
	if strings.HasPrefix(p, "/storage/emulated/0/") {
		return "/sdcard/" + strings.TrimPrefix(p, "/storage/emulated/0/")
	}
	return p
}

// videoBucket 取分组名：优先媒体库给的目录名，否则复用相册分组规则。
func videoBucket(p, name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return bucketOf(p)
}

// scanFS 按常见视频目录扫文件（媒体库不可用时兜底，拿不到时长/分辨率）。
func (v *VideoStore) scanFS(ctx context.Context) ([]VideoItem, error) {
	roots := []string{"/sdcard/DCIM", "/sdcard/Movies", "/sdcard/Movie", "/sdcard/Pictures", "/sdcard/Download"}
	var mu sync.Mutex
	var items []VideoItem
	var firstErr error
	var wg sync.WaitGroup
	for _, root := range roots {
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			cmd := "find " + shq(dir) + " -type f -exec stat -c '%s|%Y|%n' {} + 2>/dev/null"
			out, err := v.adb.Shell(ctx, cmd)
			if err != nil && strings.TrimSpace(out) == "" {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			var local []VideoItem
			for _, line := range strings.Split(out, "\n") {
				parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
				if len(parts) != 3 {
					continue
				}
				p := parts[2]
				if !IsVideoPath(p) || shouldSkip(p) {
					continue
				}
				size, _ := strconv.ParseInt(parts[0], 10, 64)
				mtime, _ := strconv.ParseInt(parts[1], 10, 64)
				local = append(local, VideoItem{
					Path:   p,
					Name:   path.Base(p),
					Bucket: videoBucket(p, ""),
					Ext:    strings.ToLower(path.Ext(p)),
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
		return nil, firstErr
	}
	sortVideos(items)
	return items, nil
}

func sortVideos(items []VideoItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Mtime != items[j].Mtime {
			return items[i].Mtime > items[j].Mtime
		}
		return items[i].Path < items[j].Path
	})
}
