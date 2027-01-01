package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"androidtool/internal/adb"
)

// 前端可选的日志缓冲区（顺序即展示顺序）。
var logBufferChoices = []struct {
	name  string
	label string
	hint  string
}{
	{"main", "主日志", "应用与系统常规日志（logcat -b main）"},
	{"system", "系统", "系统服务日志（logcat -b system）"},
	{"crash", "崩溃", "崩溃与 ANR 日志（logcat -b crash）"},
	{"events", "事件", "系统事件流 events（logcat -b events）"},
	{"radio", "通信", "电话与网络日志（logcat -b radio）"},
	{"kernel", "内核", "内核环形缓冲（多数机型需要 root）"},
	{"all", "全部", "main + system + crash + events + radio"},
}

// logFilterFromQuery 从请求参数解析日志过滤条件。
func logFilterFromQuery(r *http.Request) adb.LogFilter {
	q := r.URL.Query()
	return adb.LogFilter{
		Buffer: q.Get("buffer"),
		Level:  q.Get("level"),
		Tag:    strings.TrimSpace(q.Get("tag")),
	}
}

// handleLogBuffers 列出缓冲区及其可用状态和容量。
func (s *Server) handleLogBuffers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	sizes := map[string]adb.LogBuffer{}
	if list, err := s.adb.LogcatBuffers(ctx); err == nil {
		for _, b := range list {
			sizes[b.Name] = b
		}
	}

	type item struct {
		Name      string `json:"name"`
		Label     string `json:"label"`
		Hint      string `json:"hint"`
		Available bool   `json:"available"`
		Size      string `json:"size"`
		Readable  string `json:"readable"`
	}
	out := make([]item, len(logBufferChoices))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, c := range logBufferChoices {
		out[i] = item{Name: c.name, Label: c.label, Hint: c.hint}
		if b, ok := sizes[c.name]; ok {
			out[i].Size = b.Size
			out[i].Readable = b.Readable
		}
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i].Available = s.adb.LogcatBufferProbe(ctx, name)
		}(i, c.name)
	}
	wg.Wait()

	// all 只要有任意一个子缓冲区可用就算可用
	for i := range out {
		if out[i].Name == "all" && !out[i].Available {
			for _, other := range out {
				if other.Available && other.Name != "all" {
					out[i].Available = true
					break
				}
			}
		}
	}
	writeJSON(w, map[string]any{"buffers": out})
}

// handleLogSnapshot 取一段最近的日志（静止读取，适合首次进入页面）。
func (s *Server) handleLogSnapshot(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lines, _ := strconv.Atoi(q.Get("lines"))
	lines = clampInt(lines, 1, 5000, 500)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	entries, err := s.adb.LogcatSnapshot(ctx, logFilterFromQuery(r), lines, q.Get("q"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"lines": entries, "count": len(entries)})
}

// handleLogStream 以 NDJSON 持续推送实时日志，一行一条。
func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stream, err := s.adb.LogcatStream(ctx, logFilterFromQuery(r))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer stream.Close()

	st := newStreamer(w)
	needle := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	err = adb.ScanLogStream(ctx, stream, func(e adb.LogEntry) {
		if needle != "" && !strings.Contains(strings.ToLower(e.Tag+" "+e.Msg), needle) {
			return
		}
		st.send(map[string]any{"type": "line", "entry": e})
	})
	if err != nil && ctx.Err() == nil {
		st.fail(err)
		return
	}
	st.send(map[string]any{"type": "end"})
}

// handleLogClear 清空设备上的日志缓冲区。
func (s *Server) handleLogClear(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Buffer string `json:"buffer"`
	}
	_ = readJSON(r, &body)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if err := s.adb.ClearLogs(ctx, body.Buffer); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
