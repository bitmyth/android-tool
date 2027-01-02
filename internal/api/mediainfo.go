package api

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"androidtool/internal/adb"
	"androidtool/internal/exif"
)

// ---------- 照片详情 / 删除 ----------

type infoRow struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type infoSection struct {
	Title string    `json:"title"`
	Rows  []infoRow `json:"rows"`
}

type infoGPS struct {
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Altitude     float64 `json:"altitude"`
	HasAltitude  bool    `json:"hasAltitude"`
	Direction    float64 `json:"direction"`
	HasDirection bool    `json:"hasDirection"`
	Time         string  `json:"time"`
	AMapURL      string  `json:"amapUrl"`
	OSMURL       string  `json:"osmUrl"`
	GoogleURL    string  `json:"googleUrl"`
}

// handleMediaInfo 汇总一张照片的所有可得信息：文件属性、尺寸、完整 EXIF、GPS 定位。
func (s *Server) handleMediaInfo(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	item, ok := s.media.Item(p)
	if !ok {
		item = adb.MediaItem{
			Path:   p,
			Name:   path.Base(p),
			Bucket: "—",
			Ext:    strings.ToLower(path.Ext(p)),
		}
		item.Size, item.Mtime = s.adb.Stat(ctx, p)
	}

	// EXIF 位于文件前部，只取文件头即可，避免为看信息拉整张大图
	head, headErr := s.readHead(ctx, p, 1<<19)
	var meta *exif.Result
	exifErr := ""
	if headErr != nil {
		exifErr = "读取文件头失败：" + headErr.Error()
	} else if res, err := exif.Parse(head); err != nil {
		exifErr = "该图片没有可读取的 EXIF（HEIC/WebP 或已被处理过的图片常见）：" + err.Error()
	} else {
		meta = res
	}

	width, height, format := 0, 0, ""
	if meta != nil {
		width, height = meta.Width, meta.Height
	}
	if width <= 0 || height <= 0 {
		if cfg, f, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
			width, height, format = cfg.Width, cfg.Height, f
		}
	}
	if format == "" {
		format = strings.TrimPrefix(strings.ToLower(path.Ext(p)), ".")
	}

	groups := map[string][]infoRow{}
	if meta != nil {
		for _, t := range meta.Tags {
			groups[t.Group] = append(groups[t.Group], infoRow{Key: t.Name, Value: t.Value})
		}
	}

	var sections []infoSection
	addSection := func(title string, rows []infoRow) {
		if len(rows) > 0 {
			sections = append(sections, infoSection{Title: title, Rows: rows})
		}
	}

	// 文件
	fileRows := []infoRow{
		{Key: "文件名", Value: item.Name},
		{Key: "完整路径", Value: item.Path},
		{Key: "所在相册", Value: item.Bucket},
		{Key: "文件类型", Value: fmt.Sprintf("%s（%s）", mimeFor(p), format)},
		{Key: "文件大小", Value: fmt.Sprintf("%s（%d 字节）", humanSize(item.Size), item.Size)},
		{Key: "修改时间", Value: fmtClock(item.Mtime)},
	}
	fileRows = append(fileRows, groups["文件"]...)
	addSection("文件", fileRows)

	// 图像
	imgRows := []infoRow{}
	if width > 0 && height > 0 {
		imgRows = append(imgRows, infoRow{Key: "分辨率", Value: fmt.Sprintf("%d × %d", width, height)})
		imgRows = append(imgRows, infoRow{Key: "像素量", Value: fmt.Sprintf("%.1f 百万像素", float64(width)*float64(height)/1e6)})
		imgRows = append(imgRows, infoRow{Key: "宽高比", Value: aspectRatio(width, height)})
	}
	// 分辨率已单独展示，这里跳过重复的宽高标签
	for _, row := range groups["图像"] {
		switch row.Key {
		case "图像宽度", "图像高度", "像素宽度", "像素高度":
			continue
		}
		imgRows = append(imgRows, row)
	}
	addSection("图像", imgRows)

	// 相机 / 拍摄 / 时间
	addSection("相机", groups["相机"])
	addSection("拍摄参数", groups["拍摄"])
	addSection("时间", groups["时间"])

	// 位置
	var gpsOut *infoGPS
	var g *exif.GPS
	if meta != nil {
		g = meta.GPS
	}
	locRows := []infoRow{}
	if g != nil {
		locRows = append(locRows,
			infoRow{Key: "拍摄地点（十进制）", Value: fmt.Sprintf("%.6f, %.6f", g.Latitude, g.Longitude)},
		)
	}
	locRows = append(locRows, groups["位置"]...)
	if g != nil {
		// 海拔/定位时间等已由 GPS 标签行展示，这里只补充换算后的朝向
		if g.HasDirection && g.ImgDirection != 0 {
			locRows = append(locRows, infoRow{Key: "拍摄朝向", Value: fmt.Sprintf("%.0f°", g.ImgDirection)})
		}
		gpsOut = &infoGPS{
			Latitude:     g.Latitude,
			Longitude:    g.Longitude,
			Altitude:     g.Altitude,
			HasAltitude:  g.HasAltitude,
			Direction:    g.ImgDirection,
			HasDirection: g.HasDirection,
			Time:         g.Time,
			AMapURL:      fmt.Sprintf("https://uri.amap.com/marker?position=%.6f,%.6f&name=%s", g.Longitude, g.Latitude, "拍摄位置"),
			OSMURL:       fmt.Sprintf("https://www.openstreetmap.org/?mlat=%.6f&mlon=%.6f#map=16/%.6f/%.6f", g.Latitude, g.Longitude, g.Latitude, g.Longitude),
			GoogleURL:    fmt.Sprintf("https://www.google.com/maps?q=%.6f,%.6f", g.Latitude, g.Longitude),
		}
	} else if meta != nil || headErr == nil {
		locRows = append(locRows, infoRow{Key: "拍摄地点", Value: "该图片没有 GPS 定位信息（拍摄时可能未开启定位，或被 App 导出、裁剪、转发时去掉了 EXIF）"})
	}
	addSection("位置", locRows)

	// 其他
	addSection("其他 EXIF 标签", groups["其他"])

	if headErr != nil {
		sections = append(sections, infoSection{Title: "EXIF", Rows: []infoRow{{Key: "读取失败", Value: exifErr}}})
	} else if meta == nil {
		sections = append(sections, infoSection{Title: "EXIF", Rows: []infoRow{{Key: "说明", Value: exifErr}}})
	}

	writeJSON(w, map[string]any{
		"path":      item.Path,
		"name":      item.Name,
		"bucket":    item.Bucket,
		"ext":       item.Ext,
		"mime":      mimeFor(p),
		"size":      item.Size,
		"mtime":     item.Mtime,
		"width":     width,
		"height":    height,
		"format":    format,
		"exifOk":    meta != nil,
		"exifError": exifErr,
		"gps":       gpsOut,
		"tagCount":  tagCount(meta),
		"sections":  sections,
	})
}

func tagCount(r *exif.Result) int {
	if r == nil {
		return 0
	}
	return len(r.Tags)
}

// handleMediaDelete 删除手机上的照片（不可恢复）。
func (s *Server) handleMediaDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要删除的照片")
		return
	}
	if len(req.Paths) > 500 {
		writeErr(w, http.StatusBadRequest, "一次最多删除 500 张照片")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	type failure struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	removed := make([]string, 0, len(req.Paths))
	failures := make([]failure, 0)
	seen := map[string]bool{}

	// stream=1 时边删边推 NDJSON 进度，前端就能显示进度条
	var st *streamer
	if r.URL.Query().Get("stream") == "1" {
		st = newStreamer(w)
		st.log(fmt.Sprintf("开始删除 %d 张照片（不可恢复）", len(req.Paths)))
	}
	total := len(req.Paths)
	n := 0

	for _, raw := range req.Paths {
		p := strings.TrimSpace(raw)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		n++

		// 只允许删除照片索引目录下的图片，避免误删系统文件
		if !adb.IsPhotoPath(p) {
			failures = append(failures, failure{Path: p, Error: "不是照片目录下的图片文件，已跳过"})
			if st != nil {
				st.log("跳过 " + path.Base(p) + "：不在可删除范围")
				st.progress(n, total, "")
			}
			continue
		}
		item, _ := s.media.Item(p)
		if err := s.adb.Remove(ctx, []string{p}); err != nil {
			failures = append(failures, failure{Path: p, Error: err.Error()})
			if st != nil {
				st.log("失败 " + path.Base(p) + "：" + err.Error())
				st.progress(n, total, "")
			}
			continue
		}
		removed = append(removed, p)
		// 清理对应的缩略图缓存（列表使用 w=320）
		if item.Mtime > 0 {
			s.thumbs.Remove(fmt.Sprintf("%s|%d|320", p, item.Mtime))
		}
		if st != nil {
			st.progress(n, total, path.Base(p))
		}
	}

	s.media.Forget(removed)
	res := map[string]any{
		"ok":      len(removed) > 0,
		"removed": removed,
		"failed":  failures,
		"total":   total,
	}
	if st != nil {
		st.done(res)
		return
	}
	writeJSON(w, res)
}

func (s *Server) readHead(ctx context.Context, p string, maxBytes int64) ([]byte, error) {
	rc, err := s.adb.OpenHead(ctx, p, maxBytes)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(rc, maxBytes)); err != nil && buf.Len() == 0 {
		return nil, err
	}
	return buf.Bytes(), nil
}

func fmtClock(ts int64) string {
	if ts <= 0 {
		return "—"
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	i := -1
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.2f %s", v, units[i])
}

func aspectRatio(w, h int) string {
	a, b := w, h
	for b != 0 {
		a, b = b, a%b
	}
	if a <= 0 {
		return "—"
	}
	rw, rh := w/a, h/a
	if rw > 40 || rh > 40 {
		return fmt.Sprintf("%.3f : 1", float64(w)/float64(h))
	}
	return fmt.Sprintf("%d : %d", rw, rh)
}
