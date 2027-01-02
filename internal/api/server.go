// Package api 提供 HTTP 接口，前端由 web 包内嵌的静态资源提供。
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"androidtool/internal/adb"
	"androidtool/internal/thumb"
)

// Config 是服务配置。
type Config struct {
	DataDir string
	Version string
	Addr    string // 监听地址，封面兜底抽帧时要用它拼本机回环 URL
}

// Server 持有所有依赖并暴露 HTTP 路由。
type Server struct {
	adb    *adb.ADB
	media  *adb.MediaStore
	videos *adb.VideoStore
	thumbs *thumb.Cache
	cfg    Config

	// thumbSem 限制同时从手机拉取图片解码的并发数，避免拖垮无线链路
	thumbSem chan struct{}
	// coverSem 视频封面专用的并发闸门，和照片缩略图分开，翻视频列表时不会把照片页挤住
	coverSem chan struct{}

	// screenSem 保证同一时刻只有一路投屏在截屏
	screenSem chan struct{}

	// rec 记录投屏操作，供保存与重放
	rec *recorder
	// replaySem 保证同一时刻只有一路脚本在重放
	replaySem chan struct{}

	mu         sync.Mutex
	smsBox     string
	smsCache   []adb.Message
	smsAt      time.Time
	callsCache []adb.Call
	callsAt    time.Time

	// duCache 缓存目录体积统计（du 扫整棵树要好几秒）
	duMu    sync.Mutex
	duCache map[string]duEntry

	// uidCache 缓存 uid → 包名 映射，流量页翻页时不用反复 pm list
	uidMu    sync.Mutex
	uidCache uidMapEntry

	// screenRec 当前屏幕录制状态
	screenRec *screenRec

	mux *http.ServeMux
}

// New 创建服务。
func New(a *adb.ADB, cfg Config) *Server {
	s := &Server{
		adb:       a,
		media:     adb.NewMediaStore(a),
		videos:    adb.NewVideoStore(a),
		thumbs:    thumb.New(filepath.Join(cfg.DataDir, "cache", "thumbs")),
		cfg:       cfg,
		thumbSem:  make(chan struct{}, 4),
		coverSem:  make(chan struct{}, 8),
		screenSem: make(chan struct{}, 1),
		rec:       &recorder{},
		replaySem: make(chan struct{}, 1),
		duCache:   map[string]duEntry{},
		screenRec: &screenRec{},
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler 返回带日志与恢复中间件的 handler，静态资源由 static 提供。
func (s *Server) Handler(static http.Handler) http.Handler {
	root := http.NewServeMux()
	root.Handle("/api/", s.mux)
	root.Handle("/", static)
	return recoverMW(logMW(root))
}

func (s *Server) routes() {
	m := s.mux

	m.HandleFunc("GET /api/state", s.handleState)
	m.HandleFunc("GET /api/device/info", s.handleInfo)
	m.HandleFunc("GET /api/device/screenshot", s.handleScreenshot)
	m.HandleFunc("GET /api/device/screen/frame", s.handleScreenFrame)
	m.HandleFunc("GET /api/device/screen/stream", s.handleScreenStream)
	m.HandleFunc("GET /api/device/screen/meta", s.handleScreenMeta)

	m.HandleFunc("GET /api/logs/buffers", s.handleLogBuffers)
	m.HandleFunc("GET /api/logs/snapshot", s.handleLogSnapshot)
	m.HandleFunc("GET /api/logs/stream", s.handleLogStream)
	m.HandleFunc("POST /api/logs/clear", s.handleLogClear)
	m.HandleFunc("POST /api/device/select", s.handleSelect)
	m.HandleFunc("POST /api/device/connect", s.handleConnect)
	m.HandleFunc("POST /api/device/disconnect", s.handleDisconnect)
	m.HandleFunc("POST /api/device/key", s.handleKey)
	m.HandleFunc("POST /api/device/tap", s.handleTap)
	m.HandleFunc("POST /api/device/swipe", s.handleSwipe)
	m.HandleFunc("POST /api/device/scroll", s.handleScroll)
	m.HandleFunc("POST /api/device/text", s.handleText)

	m.HandleFunc("POST /api/record/start", s.handleRecordStart)
	m.HandleFunc("POST /api/record/stop", s.handleRecordStop)
	m.HandleFunc("POST /api/record/reset", s.handleRecordReset)
	m.HandleFunc("GET /api/record/state", s.handleRecordState)
	m.HandleFunc("GET /api/record/script", s.handleRecordScript)
	m.HandleFunc("POST /api/record/save", s.handleRecordSave)
	m.HandleFunc("GET /api/record/files", s.handleRecordFiles)
	m.HandleFunc("POST /api/record/delete", s.handleRecordDelete)
	m.HandleFunc("POST /api/record/replay", s.handleRecordReplay)

	m.HandleFunc("GET /api/sms/list", s.handleSMSList)
	m.HandleFunc("GET /api/sms/threads", s.handleSMSThreads)
	m.HandleFunc("GET /api/sms/export", s.handleSMSExport)
	m.HandleFunc("GET /api/sms/detail", s.handleSMSDetail)
	m.HandleFunc("POST /api/sms/delete", s.handleSMSDelete)

	m.HandleFunc("GET /api/calls/list", s.handleCalls)
	m.HandleFunc("GET /api/calls/detail", s.handleCallDetail)

	m.HandleFunc("GET /api/media/photos", s.handlePhotos)
	m.HandleFunc("GET /api/media/thumb", s.handleThumb)
	m.HandleFunc("GET /api/media/raw", s.handleRawMedia)
	m.HandleFunc("POST /api/media/pull", s.handleMediaPull)
	m.HandleFunc("GET /api/media/info", s.handleMediaInfo)
	m.HandleFunc("POST /api/media/delete", s.handleMediaDelete)
	m.HandleFunc("GET /api/media/videos", s.handleVideos)
	m.HandleFunc("GET /api/media/video/cover", s.handleVideoCover)
	m.HandleFunc("GET /api/media/video/stream", s.handleVideoStream)
	m.HandleFunc("POST /api/media/video/pull", s.handleVideoPull)
	m.HandleFunc("POST /api/media/video/delete", s.handleVideoDelete)

	m.HandleFunc("GET /api/fs/list", s.handleFSList)
	m.HandleFunc("GET /api/fs/download", s.handleFSDownload)
	m.HandleFunc("POST /api/fs/upload", s.handleFSUpload)
	m.HandleFunc("POST /api/fs/mkdir", s.handleFSMkdir)
	m.HandleFunc("POST /api/fs/remove", s.handleFSRemove)
	m.HandleFunc("POST /api/fs/pull", s.handleFSPull)

	m.HandleFunc("GET /api/apps", s.handleApps)
	m.HandleFunc("GET /api/apps/detail", s.handleAppDetail)
	m.HandleFunc("POST /api/apps/launch", s.handleAppLaunch)
	m.HandleFunc("POST /api/apps/stop", s.handleAppStop)
	m.HandleFunc("POST /api/apps/install", s.handleInstall)
	m.HandleFunc("POST /api/apps/uninstall", s.handleUninstall)

	m.HandleFunc("GET /api/stats", s.handleStats)
	m.HandleFunc("GET /api/storage/du", s.handleStorageDU)
	m.HandleFunc("GET /api/notifications", s.handleNotifications)
	m.HandleFunc("GET /api/net/usage", s.handleNetUsage)

	m.HandleFunc("POST /api/apps/apks", s.handleAPKExtract)

	m.HandleFunc("POST /api/device/screen/record/start", s.handleScreenRecStart)
	m.HandleFunc("GET /api/device/screen/record/state", s.handleScreenRecState)
	m.HandleFunc("POST /api/device/screen/record/stop", s.handleScreenRecStop)
	m.HandleFunc("GET /api/screen/records", s.handleScreenRecords)
	m.HandleFunc("GET /api/screen/record/file", s.handleScreenRecordFile)

	m.HandleFunc("GET /api/sync/state", s.handleSyncState)
	m.HandleFunc("POST /api/sync/run", s.handleSyncRun)
	m.HandleFunc("POST /api/sync/reset", s.handleSyncReset)

	m.HandleFunc("POST /api/collect", s.handleCollect)
	m.HandleFunc("POST /api/system/reveal", s.handleReveal)
}

// ---- 中间件 ----

func logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("panic: %v", v)
				writeErr(w, http.StatusInternalServerError, "服务内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- 响应辅助 ----

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// streamer 用于向前端推送 NDJSON 进度流。
type streamer struct {
	w  http.ResponseWriter
	fl http.Flusher
}

func newStreamer(w http.ResponseWriter) *streamer {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)
	return &streamer{w: w, fl: fl}
}

func (s *streamer) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.w.Write(append(b, '\n'))
	if s.fl != nil {
		s.fl.Flush()
	}
}

func (s *streamer) log(msg string) {
	s.send(map[string]any{"type": "log", "message": msg})
}

func (s *streamer) progress(done, total int, msg string) {
	s.send(map[string]any{"type": "progress", "done": done, "total": total, "message": msg})
}

func (s *streamer) fail(err error) {
	s.send(map[string]any{"type": "error", "message": err.Error()})
}

func (s *streamer) done(v any) {
	s.send(map[string]any{"type": "done", "result": v})
}

// dataPath 把用户传入的路径解析到 data 目录内，防止越界；绝对路径（如导出目录）直接校验。
func (s *Server) dataPath(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("路径为空")
	}
	var p string
	if filepath.IsAbs(rel) {
		p = filepath.Clean(rel)
	} else {
		p = filepath.Join(s.cfg.DataDir, filepath.Clean("/"+rel))
	}
	absData, err := filepath.Abs(s.cfg.DataDir)
	if err != nil {
		return "", err
	}
	absP, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if absP != absData && !strings.HasPrefix(absP, absData+string(os.PathSeparator)) {
		return "", errors.New("路径越界")
	}
	return absP, nil
}

func (s *Server) ensureData(sub string) (string, error) {
	p, err := s.dataPath(sub)
	if err != nil {
		return "", err
	}
	return p, os.MkdirAll(p, 0o755)
}
