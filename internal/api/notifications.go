package api

import (
	"net/http"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// handleNotifications 返回当前挂在通知栏的通知，可按关键字过滤。
func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	list, err := s.adb.Notifications(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取通知失败："+err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := make([]adb.Notification, 0, len(list))
	for _, n := range list {
		if q == "" ||
			strings.Contains(strings.ToLower(n.Package), q) ||
			strings.Contains(strings.ToLower(n.Title), q) ||
			strings.Contains(strings.ToLower(n.Text), q) {
			out = append(out, n)
		}
	}
	pkgs := map[string]bool{}
	for _, n := range out {
		pkgs[n.Package] = true
	}
	writeJSON(w, map[string]any{
		"items":       out,
		"total":       len(out),
		"allCount":    len(list),
		"packages":    len(pkgs),
		"collectedAt": time.Now().Format(time.RFC3339),
	})
}
