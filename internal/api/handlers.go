package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"androidtool/internal/adb"
	"androidtool/internal/thumb"
)

// ---------- 设备状态 ----------

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	version, verr := s.adb.Version(ctx)
	devices, derr := s.adb.Devices(ctx)
	if devices == nil {
		devices = []adb.Device{}
	}

	type adbState struct {
		Available bool   `json:"available"`
		Version   string `json:"version"`
		Path      string `json:"path"`
		Error     string `json:"error,omitempty"`
	}
	st := adbState{Available: verr == nil, Version: version, Path: s.adb.Path}
	if verr != nil {
		st.Error = verr.Error()
	}

	cur := s.adb.Serial()
	// 若当前设备已掉线则清空选择
	if cur != "" {
		found := false
		for _, d := range devices {
			if d.Serial == cur && d.State == "device" {
				found = true
			}
		}
		if !found {
			s.adb.SetSerial("")
			cur = ""
		}
	}
	if cur == "" {
		// 优先选择不带空格的序列号（同一手机多个无线连接时会出现 "xxx (2)" 这种别名）
		var first, cleanest string
		for _, d := range devices {
			if d.State != "device" {
				continue
			}
			if first == "" {
				first = d.Serial
			}
			if !strings.Contains(d.Serial, " ") {
				cleanest = d.Serial
				break
			}
		}
		cur = cleanest
		if cur == "" {
			cur = first
		}
		if cur != "" {
			s.adb.SetSerial(cur)
		}
	}

	resp := map[string]any{
		"adb":     st,
		"devices": devices,
		"current": cur,
		"dataDir": s.cfg.DataDir,
		"version": s.cfg.Version,
	}
	if derr != nil {
		resp["deviceError"] = derr.Error()
	}
	writeJSON(w, resp)
}

func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Serial string `json:"serial"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if req.Serial != "" {
		devices, err := s.adb.Devices(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		ok := false
		for _, d := range devices {
			if d.Serial == req.Serial && d.State == "device" {
				ok = true
			}
		}
		if !ok {
			writeErr(w, http.StatusBadRequest, "设备不存在或未授权")
			return
		}
	}
	s.adb.SetSerial(req.Serial)
	writeJSON(w, map[string]any{"serial": req.Serial})
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Address) == "" {
		writeErr(w, http.StatusBadRequest, "请填写 地址:端口，例如 192.168.1.20:5555")
		return
	}
	msg, err := s.adb.Connect(r.Context(), strings.TrimSpace(req.Address))
	if err != nil {
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	writeJSON(w, map[string]any{"message": msg})
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Address) == "" {
		writeErr(w, http.StatusBadRequest, "请填写要断开的地址")
		return
	}
	msg, err := s.adb.Disconnect(r.Context(), strings.TrimSpace(req.Address))
	if err != nil {
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	writeJSON(w, map[string]any{"message": msg})
}

var allowedKeys = map[string]string{
	"HOME": "KEYCODE_HOME", "BACK": "KEYCODE_BACK", "MENU": "KEYCODE_MENU",
	"POWER": "KEYCODE_POWER", "VOLUME_UP": "KEYCODE_VOLUME_UP", "VOLUME_DOWN": "KEYCODE_VOLUME_DOWN",
	"WAKEUP": "KEYCODE_WAKEUP", "SLEEP": "KEYCODE_SLEEP", "APP_SWITCH": "KEYCODE_APP_SWITCH",
}

func (s *Server) handleKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	code, ok := allowedKeys[strings.ToUpper(req.Key)]
	if !ok {
		writeErr(w, http.StatusBadRequest, "不支持的按键")
		return
	}
	if _, err := s.adb.Shell(r.Context(), "input keyevent "+code); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- 系统信息 ----------

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	info, err := s.adb.SystemInfo(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if n, err := s.adb.SMSCount(ctx); err == nil {
		info.SmsCount = n
	}
	info.PhotoCount = len(s.media.Cached())
	writeJSON(w, info)
}

func (s *Server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	data, err := s.adb.Screenshot(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		name := time.Now().Format("screen-20060102-150405") + ".png"
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}
	_, _ = w.Write(data)
}

// ---------- 短信 ----------

// loadMessages 读取短信并做短时缓存，减少重复查询。
func (s *Server) loadMessages(ctx context.Context, box string) ([]adb.Message, error) {
	s.mu.Lock()
	if len(s.smsCache) > 0 && s.smsBox == box && time.Since(s.smsAt) < 2*time.Minute {
		msgs := s.smsCache
		s.mu.Unlock()
		return msgs, nil
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	msgs, err := s.adb.ListMessages(ctx, box)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.smsCache = msgs
	s.smsBox = box
	s.smsAt = time.Now()
	s.mu.Unlock()
	return msgs, nil
}

func (s *Server) handleSMSList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	box := q.Get("box")
	if box == "" {
		box = "all"
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Get("q")))
	limit := clampInt(atoi(q.Get("limit")), 1, 2000, 100)
	offset := clampInt(atoi(q.Get("offset")), 0, 1<<20, 0)

	msgs, err := s.loadMessages(r.Context(), box)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	filtered := msgs
	if keyword != "" {
		filtered = make([]adb.Message, 0, len(msgs))
		for _, m := range msgs {
			if strings.Contains(strings.ToLower(m.Address), keyword) ||
				strings.Contains(strings.ToLower(m.Body), keyword) {
				filtered = append(filtered, m)
			}
		}
	}

	end := offset + limit
	if offset > len(filtered) {
		offset = len(filtered)
	}
	if end > len(filtered) {
		end = len(filtered)
	}
	page := filtered[offset:end]
	if page == nil {
		page = []adb.Message{}
	}

	unread := 0
	for _, m := range msgs {
		if !m.Read && m.Type == 1 {
			unread++
		}
	}

	writeJSON(w, map[string]any{
		"total":    len(msgs),
		"filtered": len(filtered),
		"unread":   unread,
		"offset":   offset,
		"limit":    limit,
		"items":    page,
	})
}

func (s *Server) handleSMSThreads(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.loadMessages(r.Context(), "all")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	threads := adb.GroupThreads(msgs)
	writeJSON(w, map[string]any{"total": len(threads), "items": threads})
}

func (s *Server) handleSMSExport(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.loadMessages(r.Context(), "all")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	stamp := time.Now().Format("20060102-150405")
	switch r.URL.Query().Get("format") {
	case "json":
		data, _ := json.MarshalIndent(map[string]any{
			"exportedAt": time.Now().Format(time.RFC3339),
			"count":      len(msgs),
			"messages":   msgs,
		}, "", "  ")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sms-`+stamp+`.json"`)
		_, _ = w.Write(data)
	default:
		data := adb.ExportMessagesCSV(msgs)
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sms-`+stamp+`.csv"`)
		_, _ = w.Write(data)
	}
}

// ---------- 照片 ----------

func (s *Server) handlePhotos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	refresh := q.Get("refresh") == "1"
	bucket := q.Get("bucket")
	offset := clampInt(atoi(q.Get("offset")), 0, 1<<20, 0)
	limit := clampInt(atoi(q.Get("limit")), 1, 500, 60)

	items, _, err := s.media.Photos(r.Context(), refresh)
	if err != nil && len(items) == 0 {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	// 空列表 + 正在扫描 = 前端需要稍后重试
	scanning := len(items) == 0 && s.media.Busy()

	all := items
	if bucket != "" && bucket != "全部" {
		all = make([]adb.MediaItem, 0, len(items))
		for _, it := range items {
			if it.Bucket == bucket {
				all = append(all, it)
			}
		}
	}
	total := len(all)
	end := offset + limit
	if offset > total {
		offset = total
	}
	if end > total {
		end = total
	}
	page := all[offset:end]
	if page == nil {
		page = []adb.MediaItem{}
	}

	writeJSON(w, map[string]any{
		"total":    total,
		"allTotal": len(items),
		"offset":   offset,
		"limit":    limit,
		"scanning": scanning,
		"buckets":  adb.GroupBuckets(items),
		"items":    page,
	})
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := q.Get("path")
	if p == "" {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	width := clampInt(atoi(q.Get("w")), 80, 1600, 320)
	key := fmt.Sprintf("%s|%s|%d", p, q.Get("v"), width)

	if data, ok := s.thumbs.Get(key); ok {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		_, _ = w.Write(data)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	// 限制并发拉取数量，队列过长时直接放弃，交给前端重试
	select {
	case s.thumbSem <- struct{}{}:
		defer func() { <-s.thumbSem }()
	case <-ctx.Done():
		writeErr(w, http.StatusServiceUnavailable, "缩略图生成繁忙，请稍后再试")
		return
	}

	data, err := s.readDeviceFile(ctx, p, 80<<20)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	img, _, derr := image.Decode(bytes.NewReader(data))
	if derr != nil {
		// 解码失败（如 HEIC）时回退到原图，由浏览器决定能否显示
		writeRawBytes(w, p, data, false)
		return
	}
	out, rerr := thumbResize(img, width)
	if rerr != nil {
		writeRawBytes(w, p, data, false)
		return
	}
	s.thumbs.Put(key, out)
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(out)
}

func (s *Server) handleRawMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := q.Get("path")
	if p == "" {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	download := q.Get("download") == "1"

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	size, _ := s.adb.Stat(ctx, p)
	rc, err := s.adb.OpenRead(ctx, p)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer rc.Close()

	ctype := mimeFor(p)
	w.Header().Set("Content-Type", ctype)
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Content-Disposition", contentDisposition(path.Base(p), download))
	_, _ = io.Copy(w, rc)
}

func (s *Server) readDeviceFile(ctx context.Context, p string, maxBytes int64) ([]byte, error) {
	rc, err := s.adb.OpenRead(ctx, p)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(rc, maxBytes))
	if err != nil && n == 0 {
		return nil, err
	}
	return buf.Bytes(), nil
}

// handleMediaPull 把照片批量拉取到电脑（服务端目录）。
func (s *Server) handleMediaPull(w http.ResponseWriter, r *http.Request) {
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
		items := s.media.Cached()
		if len(items) == 0 {
			items, _, _ = s.media.Photos(r.Context(), false)
		}
		for _, it := range items {
			if req.Bucket != "" && it.Bucket != req.Bucket {
				continue
			}
			paths = append(paths, it.Path)
		}
	}
	if len(paths) == 0 {
		writeErr(w, http.StatusBadRequest, "没有可拉取的照片，请先刷新照片列表")
		return
	}

	dest := req.Dest
	if dest == "" {
		dest = "pulls/photos-" + time.Now().Format("20060102-150405")
	}
	destAbs, err := s.ensureData(dest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	st := newStreamer(w)
	st.log(fmt.Sprintf("开始拉取 %d 个文件到 %s", len(paths), destAbs))
	dn, fl, lastErr := s.pullMany(r.Context(), st, paths, destAbs)
	res := map[string]any{"dir": destAbs, "done": dn, "failed": fl, "total": len(paths)}
	if lastErr != "" {
		res["lastError"] = lastErr
	}
	st.done(res)
}

// pullMany 并发拉取文件，边拉边向前端推进度。
func (s *Server) pullMany(ctx context.Context, st *streamer, paths []string, destAbs string) (int, int, string) {
	type job struct {
		remote string
		local  string
	}
	total := len(paths)
	jobs := make(chan job)
	var mu sync.Mutex
	done, failed := 0, 0
	var lastErr string

	// 3 个并发避免 USB / 无线链路拥塞
	workers := 3
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				err := s.adb.Pull(ctx, j.remote, j.local)
				mu.Lock()
				done++
				if err != nil {
					failed++
					lastErr = err.Error()
					if failed <= 5 {
						st.log("失败: " + j.remote + " - " + err.Error())
					}
				}
				if done%10 == 0 || done == total {
					st.progress(done, total, path.Base(j.remote))
				}
				mu.Unlock()
			}
		}()
	}

	for _, remote := range paths {
		if ctx.Err() != nil {
			break
		}
		rel := strings.TrimPrefix(remote, "/sdcard")
		rel = strings.TrimPrefix(rel, "/")
		local := filepath.Join(destAbs, filepath.FromSlash(path.Dir(rel)))
		if err := os.MkdirAll(local, 0o755); err != nil {
			continue
		}
		jobs <- job{remote: remote, local: filepath.Join(local, path.Base(remote))}
	}
	close(jobs)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	return done, failed, lastErr
}

// ---------- 文件 ----------

func (s *Server) handleFSList(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/sdcard"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	entries, err := s.adb.ListDir(ctx, p)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if entries == nil {
		entries = []adb.FSEntry{}
	}
	parent := path.Dir(path.Clean(p))
	if parent == p {
		parent = ""
	}
	writeJSON(w, map[string]any{"path": path.Clean(p), "parent": parent, "entries": entries})
}

func (s *Server) handleFSDownload(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Minute)
	defer cancel()

	size, _ := s.adb.Stat(ctx, p)
	rc, err := s.adb.OpenRead(ctx, p)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.Header().Set("Content-Disposition", contentDisposition(path.Base(p), true))
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleFSUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传内容失败: "+err.Error())
		return
	}
	dest := r.FormValue("path")
	if dest == "" {
		dest = "/sdcard/Download"
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "没有收到文件")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	var pushed []string
	for _, fh := range files {
		src, err := fh.Open()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		tmp, err := os.CreateTemp(filepath.Join(s.cfg.DataDir, "tmp"), "upload-*")
		if err != nil {
			src.Close()
			writeErr(w, http.StatusInternalServerError, "创建临时文件失败: "+err.Error())
			return
		}
		_, cpErr := io.Copy(tmp, src)
		src.Close()
		tmp.Close()
		if cpErr != nil {
			os.Remove(tmp.Name())
			writeErr(w, http.StatusInternalServerError, "写入临时文件失败: "+cpErr.Error())
			return
		}

		name := sanitizeFilename(filepath.Base(fh.Filename))
		remote := path.Join(dest, name)
		_, pushErr := s.adb.Push(ctx, tmp.Name(), remote)
		os.Remove(tmp.Name())
		if pushErr != nil {
			writeErr(w, http.StatusBadGateway, pushErr.Error())
			return
		}
		pushed = append(pushed, remote)
	}
	writeJSON(w, map[string]any{"ok": true, "pushed": pushed})
}

func (s *Server) handleFSMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeErr(w, http.StatusBadRequest, "请填写目录路径")
		return
	}
	if err := s.adb.Mkdir(r.Context(), req.Path); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleFSRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要删除的项")
		return
	}
	if err := s.adb.Remove(r.Context(), req.Paths); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "removed": len(req.Paths)})
}

func (s *Server) handleFSPull(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
		Dest  string   `json:"dest"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要拉取的文件")
		return
	}
	dest := req.Dest
	if dest == "" {
		dest = "pulls/files-" + time.Now().Format("20060102-150405")
	}
	destAbs, err := s.ensureData(dest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	st := newStreamer(w)
	st.log(fmt.Sprintf("开始拉取 %d 个文件到 %s", len(req.Paths), destAbs))
	s.pullMany(r.Context(), st, req.Paths, destAbs)
}

// ---------- 应用 ----------

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := q.Get("filter")
	if filter == "" {
		filter = "third"
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Get("q")))

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	apps, err := s.adb.ListApps(ctx, filter)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if keyword != "" {
		kept := make([]adb.App, 0, len(apps))
		for _, a := range apps {
			if strings.Contains(strings.ToLower(a.Package), keyword) {
				kept = append(kept, a)
			}
		}
		apps = kept
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Package < apps[j].Package })
	writeJSON(w, map[string]any{"total": len(apps), "items": apps})
}

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1024 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传内容失败: "+err.Error())
		return
	}
	file, hdr, err := r.FormFile("apk")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择 APK 文件")
		return
	}
	defer file.Close()

	tmp, err := os.CreateTemp(filepath.Join(s.cfg.DataDir, "tmp"), "install-*.apk")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建临时文件失败")
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		writeErr(w, http.StatusInternalServerError, "保存 APK 失败: "+err.Error())
		return
	}
	tmp.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	st := newStreamer(w)
	st.log(fmt.Sprintf("已接收 %s（%.1f MB），开始安装…", hdr.Filename, float64(hdr.Size)/(1<<20)))
	installErr := s.adb.Install(ctx, tmp.Name(), func(line string) { st.log(line) })
	if installErr != nil {
		st.fail(installErr)
		return
	}
	st.done(map[string]any{"file": hdr.Filename, "message": "安装成功"})
}

func (s *Server) handleUninstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Package  string `json:"package"`
		KeepData bool   `json:"keepData"`
	}
	if err := readJSON(r, &req); err != nil || req.Package == "" {
		writeErr(w, http.StatusBadRequest, "请指定包名")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	msg, err := s.adb.Uninstall(ctx, req.Package, req.KeepData)
	if err != nil {
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": msg})
}

// ---------- 一键采集 ----------

func (s *Server) handleCollect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IncludePhotos bool `json:"includePhotos"` // 是否把照片文件也复制过来
	}
	_ = readJSON(r, &req)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()

	stamp := time.Now().Format("20060102-150405")
	dir, err := s.ensureData("export/" + stamp)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	st := newStreamer(w)
	steps := 5
	step := 0
	st.log("采集目录: " + dir)

	// 1. 系统信息
	step++
	st.progress(step, steps, "采集系统信息")
	info, infoErr := s.adb.SystemInfo(ctx)
	if infoErr == nil {
		writeJSONFile(filepath.Join(dir, "system-info.json"), info)
	} else {
		st.log("系统信息采集失败: " + infoErr.Error())
	}

	// 2. 短信
	step++
	st.progress(step, steps, "采集短信")
	msgs, smsErr := s.adb.ListMessages(ctx, "all")
	if smsErr == nil {
		writeJSONFile(filepath.Join(dir, "sms.json"), map[string]any{
			"count": len(msgs), "messages": msgs,
		})
		writeFile(filepath.Join(dir, "sms.csv"), adb.ExportMessagesCSV(msgs))
		st.log(fmt.Sprintf("短信 %d 条", len(msgs)))
	} else {
		st.log("短信采集失败: " + smsErr.Error())
	}

	// 3. 照片清单
	step++
	st.progress(step, steps, "扫描照片")
	photos, _, phErr := s.media.Photos(ctx, true)
	if phErr != nil {
		st.log("照片扫描失败: " + phErr.Error())
	}
	writeJSONFile(filepath.Join(dir, "photos.json"), map[string]any{
		"count": len(photos), "items": photos,
	})
	st.log(fmt.Sprintf("照片 %d 个", len(photos)))
	// 4. 应用清单
	step++
	st.progress(step, steps, "采集应用列表")
	if apps, err := s.adb.ListApps(ctx, "all"); err == nil {
		writeJSONFile(filepath.Join(dir, "apps.json"), map[string]any{"count": len(apps), "items": apps})
		st.log(fmt.Sprintf("应用 %d 个", len(apps)))
	} else {
		st.log("应用列表采集失败: " + err.Error())
	}

	// 5. 文件树
	step++
	st.progress(step, steps, "扫描文件树")
	files, treeErr := s.adb.FileTree(ctx, "/sdcard", 4, 30000)
	if treeErr != nil {
		st.log("文件树扫描失败: " + treeErr.Error())
	}
	writeJSONFile(filepath.Join(dir, "files.json"), map[string]any{
		"count": len(files), "root": "/sdcard", "items": files,
	})
	st.log(fmt.Sprintf("文件 %d 个", len(files)))

	// 可选：把照片真实文件也复制过来
	if req.IncludePhotos && len(photos) > 0 {
		dest := filepath.Join(dir, "photos")
		_ = os.MkdirAll(dest, 0o755)
		paths := make([]string, 0, len(photos))
		for _, p := range photos {
			paths = append(paths, p.Path)
		}
		st.log(fmt.Sprintf("开始复制 %d 张照片…", len(paths)))
		dn, fl, _ := s.pullMany(ctx, st, paths, dest)
		st.log(fmt.Sprintf("照片复制完成：成功 %d，失败 %d", dn, fl))
	}

	serial := ""
	if info != nil {
		serial = info.Serial
	}

	// 汇总
	summary := fmt.Sprintf(`# Android 设备采集报告

- 采集时间: %s
- 设备序列号: %s
- 短信条数: %d
- 照片数量: %d
- 文件数量: %d
- 数据目录: %s

文件说明:
- system-info.json  设备系统信息（属性、电池、存储、内存）
- sms.json / sms.csv 全部短信
- photos.json       照片清单（路径、大小、时间）
- apps.json         已安装应用
- files.json        /sdcard 文件树
`, time.Now().Format("2006-01-02 15:04:05"), serial, len(msgs), len(photos), len(files), dir)
	writeFile(filepath.Join(dir, "summary.md"), []byte(summary))

	st.done(map[string]any{"dir": dir, "sms": len(msgs), "photos": len(photos), "files": len(files)})
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	abs, err := s.dataPath(req.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(abs); err != nil {
		writeErr(w, http.StatusBadRequest, "目录不存在: "+abs)
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", abs)
	case "windows":
		cmd = exec.Command("explorer", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	if err := cmd.Start(); err != nil {
		writeErr(w, http.StatusInternalServerError, "打开目录失败: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "path": abs})
}

// ---------- 工具函数 ----------

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func clampInt(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, `"`, "")
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// contentDisposition 生成兼容中文文件名的响应头（RFC 5987）。
func contentDisposition(name string, attachment bool) string {
	disp := "inline"
	if attachment {
		disp = "attachment"
	}
	clean := sanitizeFilename(name)
	var b strings.Builder
	ascii := true
	for _, r := range clean {
		if r < 32 || r > 126 {
			ascii = false
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	if ascii {
		return fmt.Sprintf(`%s; filename="%s"`, disp, clean)
	}
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disp, b.String(), url.PathEscape(clean))
}

func mimeFor(p string) string {
	ext := strings.ToLower(path.Ext(p))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".heic", ".heif":
		return "image/heic"
	case ".mp4":
		return "video/mp4"
	case ".json":
		return "application/json"
	case ".txt", ".log", ".md":
		return "text/plain; charset=utf-8"
	case ".apk":
		return "application/vnd.android.package-archive"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func writeRawBytes(w http.ResponseWriter, p string, data []byte, download bool) {
	w.Header().Set("Content-Type", mimeFor(p))
	if download {
		w.Header().Set("Content-Disposition", contentDisposition(path.Base(p), true))
	}
	_, _ = w.Write(data)
}

func writeJSONFile(p string, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, data, 0o644)
}

func writeFile(p string, data []byte) {
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, data, 0o644)
}

// thumbResize 由 thumb 包实现，这里做一层薄封装方便替换质量参数。
func thumbResize(img image.Image, width int) ([]byte, error) {
	return thumb.Resize(img, width, 82)
}
