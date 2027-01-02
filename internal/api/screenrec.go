package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// screenRec 是当前这一路屏幕录制的状态（服务端只允许同时录一路）。
type screenRec struct {
	mu      sync.Mutex
	pid     int
	remote  string
	startAt time.Time
	limit   int
	bitrate int
	woke    bool
}

// handleScreenRecStart 在手机上开始录屏。
func (s *Server) handleScreenRecStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Limit   int `json:"limit"`
		Bitrate int `json:"bitrate"`
	}
	_ = readJSON(r, &req)

	rec := s.screenRec
	rec.mu.Lock()
	defer rec.mu.Unlock()

	if rec.pid > 0 && s.adb.ScreenRecordAlive(r.Context(), rec.pid) {
		writeErr(w, http.StatusConflict, "已经在录制了，先停止上一段")
		return
	}

	if req.Limit <= 0 || req.Limit > 180 {
		req.Limit = 180
	}
	if req.Bitrate <= 0 {
		req.Bitrate = 8000000
	}
	remote := fmt.Sprintf("/sdcard/Movies/toolbox-rec-%s.mp4", time.Now().Format("20060102-150405"))
	pid, woke, err := s.adb.ScreenRecordStart(r.Context(), remote, req.Limit, req.Bitrate)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "开始录制失败："+err.Error())
		return
	}
	rec.pid = pid
	rec.remote = remote
	rec.startAt = time.Now()
	rec.limit = req.Limit
	rec.bitrate = req.Bitrate
	rec.woke = woke != nil && *woke
	writeJSON(w, map[string]any{
		"running": true, "pid": pid, "remote": remote,
		"limit": req.Limit, "bitrate": req.Bitrate, "startedAt": rec.startAt.Format(time.RFC3339),
	})
}

// handleScreenRecState 返回录制状态（前端 1s 轮询画计时）。
func (s *Server) handleScreenRecState(w http.ResponseWriter, r *http.Request) {
	rec := s.screenRec
	rec.mu.Lock()
	defer rec.mu.Unlock()
	res := map[string]any{"running": false, "limit": rec.limit, "bitrate": rec.bitrate}
	if rec.pid == 0 {
		writeJSON(w, res)
		return
	}
	running := s.adb.ScreenRecordAlive(r.Context(), rec.pid)
	res["running"] = running
	res["pid"] = rec.pid
	res["remote"] = rec.remote
	res["elapsedMs"] = time.Since(rec.startAt).Milliseconds()
	res["startedAt"] = rec.startAt.Format(time.RFC3339)
	writeJSON(w, res)
}

// handleScreenRecStop 停止录制、把 mp4 拉到电脑、删掉手机上的临时文件。
func (s *Server) handleScreenRecStop(w http.ResponseWriter, r *http.Request) {
	rec := s.screenRec
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.pid == 0 {
		writeErr(w, http.StatusBadRequest, "没有正在进行的录制")
		return
	}
	pid, remote, started := rec.pid, rec.remote, rec.startAt
	rec.pid = 0

	if err := s.adb.ScreenRecordStop(r.Context(), pid, remote); err != nil {
		writeErr(w, http.StatusInternalServerError, "停止录制失败："+err.Error())
		return
	}
	dir, err := s.ensureData("records")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := fmt.Sprintf("screen-%s.mp4", started.Format("20060102-150405"))
	local := filepath.Join(dir, name)
	if err := s.adb.Pull(r.Context(), remote, local); err != nil {
		writeErr(w, http.StatusInternalServerError, "把录像拉回电脑失败："+err.Error())
		return
	}
	size, mtime := s.adb.Stat(r.Context(), remote)
	_ = mtime
	_, _ = s.adb.Shell(r.Context(), "rm -f "+shqRemote(remote))

	fi, _ := os.Stat(local)
	var bytes int64
	if fi != nil {
		bytes = fi.Size()
	}
	writeJSON(w, map[string]any{
		"name":       name,
		"file":       local,
		"size":       bytes,
		"url":        "/api/screen/record/file?name=" + name,
		"remote":     remote,
		"remoteSize": size,
	})
}

// handleScreenRecordFile 下载/预览录制好的录像。
func (s *Server) handleScreenRecordFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		writeErr(w, http.StatusBadRequest, "文件名无效")
		return
	}
	dir, err := s.dataPath("records")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	full := filepath.Join(dir, filepath.Base(name))
	fi, err := os.Stat(full)
	if err != nil {
		writeErr(w, http.StatusNotFound, "找不到这个录像")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, fi.Name()))
	http.ServeFile(w, r, full)
}

// handleScreenRecords 列出已录好的文件，方便下载。
func (s *Server) handleScreenRecords(w http.ResponseWriter, r *http.Request) {
	dir, err := s.dataPath("records")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	entries, _ := os.ReadDir(dir)
	type item struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		At   string `json:"at"`
		URL  string `json:"url"`
	}
	var list []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".mp4") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, item{Name: e.Name(), Size: info.Size(), At: info.ModTime().Format(time.RFC3339), URL: "/api/screen/record/file?name=" + e.Name()})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].At > list[j].At })
	writeJSON(w, map[string]any{"items": list, "dir": dir, "total": len(list)})
}
