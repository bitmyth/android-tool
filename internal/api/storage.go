package api

import (
	"net/http"
	"path"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// duEntry 是一份带时间的目录体积缓存：du 扫整棵子树要好几秒，短时间内重复点同一层没必要重扫。
type duEntry struct {
	at    time.Time
	usage *adb.DirUsage
}

// handleStorageDU 返回某个目录下各子目录的体积排行。
func (s *Server) handleStorageDU(w http.ResponseWriter, r *http.Request) {
	dir := strings.TrimSpace(r.URL.Query().Get("path"))
	if dir == "" {
		dir = "/sdcard"
	}
	if !strings.HasPrefix(dir, "/") {
		dir = "/sdcard/" + dir
	}
	dir = path.Clean(dir)
	if !strings.HasPrefix(dir, "/sdcard") && !strings.HasPrefix(dir, "/storage") {
		writeErr(w, http.StatusBadRequest, "只支持分析手机存储（/sdcard）下的目录")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"

	s.duMu.Lock()
	ent, ok := s.duCache[dir]
	s.duMu.Unlock()
	if ok && !refresh && time.Since(ent.at) < 60*time.Second {
		writeJSON(w, map[string]any{
			"path":       ent.usage.Path,
			"parent":     parentDir(ent.usage.Path),
			"totalKb":    ent.usage.TotalKB,
			"totalBytes": ent.usage.TotalByte,
			"items":      ent.usage.Items,
			"cached":     true,
			"scannedAt":  ent.at.Format(time.RFC3339),
		})
		return
	}

	usage, err := s.adb.DirSizes(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "统计目录体积失败："+err.Error())
		return
	}
	s.duMu.Lock()
	s.duCache[dir] = duEntry{at: time.Now(), usage: usage}
	s.duMu.Unlock()

	writeJSON(w, map[string]any{
		"path":       usage.Path,
		"parent":     parentDir(usage.Path),
		"totalKb":    usage.TotalKB,
		"totalBytes": usage.TotalByte,
		"items":      usage.Items,
		"cached":     false,
		"scannedAt":  time.Now().Format(time.RFC3339),
	})
}

func parentDir(p string) string {
	if p == "" || p == "/" {
		return ""
	}
	parent := path.Dir(p)
	if parent == "/" || parent == "." || parent == p {
		return ""
	}
	if !strings.HasPrefix(parent, "/sdcard") && !strings.HasPrefix(parent, "/storage") {
		return ""
	}
	return parent
}
