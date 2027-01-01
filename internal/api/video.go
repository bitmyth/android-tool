package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// handleVideos 分页返回手机上的视频列表。
func (s *Server) handleVideos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	refresh := q.Get("refresh") == "1"
	bucket := q.Get("bucket")
	album := bucket
	offset := clampInt(atoi(q.Get("offset")), 0, 1<<20, 0)
	limit := clampInt(atoi(q.Get("limit")), 1, 500, 40)

	items, _, err := s.videos.Videos(r.Context(), refresh)
	if err != nil && len(items) == 0 {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	scanning := len(items) == 0 && s.videos.Busy()

	all := items
	if bucket != "" && bucket != "全部" {
		all = make([]adb.VideoItem, 0, len(items))
		for _, it := range items {
			if it.Bucket == bucket {
				all = append(all, it)
			}
		}
	}
	total := len(all)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := all[offset:end]
	if page == nil {
		page = []adb.VideoItem{}
	}

	var bytesTotal int64
	var durTotal int64
	for _, it := range all {
		bytesTotal += it.Size
		durTotal += it.Duration
	}

	writeJSON(w, map[string]any{
		"total":       total,
		"allTotal":    len(items),
		"offset":      offset,
		"limit":       limit,
		"scanning":    scanning,
		"buckets":     adb.GroupVideoBuckets(items),
		"items":       page,
		"bytes":       bytesTotal,
		"durationSum": durTotal,
		"bucket":      album,
	})
}

// handleVideoStream 把手机上的视频流给浏览器，支持 Range 以拖动进度条。
func (s *Server) handleVideoStream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := strings.TrimSpace(q.Get("path"))
	id := atoi(q.Get("id"))
	if p == "" && id > 0 {
		if it, ok := s.videos.Item("", int64(id)); ok {
			p = it.Path
		}
	}
	if p == "" || !adb.IsVideoPath(p) {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数或不是视频文件")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	size, _ := s.adb.Stat(ctx, p)
	ctype := mimeFor(p)
	name := path.Base(p)
	download := q.Get("download") == "1"

	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Header().Set("Content-Disposition", contentDisposition(name, download))
	if size > 0 {
		w.Header().Set("Accept-Ranges", "bytes")
	}

	start, end, partial := parseRange(r.Header.Get("Range"), size)
	var rc io.ReadCloser
	var err error
	if partial {
		rc, err = s.adb.OpenRange(ctx, p, start)
	} else {
		start, end = 0, size-1
		rc, err = s.adb.OpenRead(ctx, p)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer rc.Close()

	if partial {
		length := end - start + 1
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.CopyN(w, rc, length)
		return
	}

	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	_, _ = io.Copy(w, rc)
}

// parseRange 解析单段 Range 请求头，返回闭区间 [start,end]。
func parseRange(h string, size int64) (start, end int64, ok bool) {
	if size <= 0 || !strings.HasPrefix(h, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(h, "bytes=")
	if i := strings.Index(spec, ","); i >= 0 { // 多段只取第一段
		spec = spec[:i]
	}
	a, b, found := strings.Cut(strings.TrimSpace(spec), "-")
	if !found {
		return 0, 0, false
	}
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" { // 后缀范围（最后 N 字节），播放器基本不用
		return 0, 0, false
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	if b == "" {
		end = size - 1
	} else if end, err = strconv.ParseInt(b, 10, 64); err != nil {
		return 0, 0, false
	}
	if start < 0 {
		start = 0
	}
	if end >= size {
		end = size - 1
	}
	if start > end {
		return 0, 0, false
	}
	return start, end, true
}

// handleVideoPull 把视频拉取到电脑（服务端目录），复用照片那套进度流。
func (s *Server) handleVideoPull(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths  []string `json:"paths"`
		All    bool     `json:"all"`
		Bucket string   `json:"bucket"`
		Dest   string   `json:"dest"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}

	paths := req.Paths
	if len(paths) == 0 {
		items := s.videos.Cached()
		if len(items) == 0 {
			items, _, _ = s.videos.Videos(r.Context(), false)
		}
		for _, it := range items {
			if req.Bucket != "" && it.Bucket != req.Bucket {
				continue
			}
			paths = append(paths, it.Path)
		}
	}
	if len(paths) == 0 {
		writeErr(w, http.StatusBadRequest, "没有可拉取的视频，请先刷新视频列表")
		return
	}

	dest := req.Dest
	if dest == "" {
		dest = "pulls/videos-" + time.Now().Format("20060102-150405")
	}
	destAbs, err := s.ensureData(dest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	st := newStreamer(w)
	st.log(fmt.Sprintf("开始拉取 %d 个视频到 %s", len(paths), destAbs))
	dn, fl, lastErr := s.pullMany(r.Context(), st, paths, destAbs)
	res := map[string]any{"dir": destAbs, "done": dn, "failed": fl, "total": len(paths)}
	if lastErr != "" {
		res["lastError"] = lastErr
	}
	st.done(res)
}
