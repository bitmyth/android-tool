package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// ---------- 短信详情 / 删除 ----------

func (s *Server) handleSMSDetail(w http.ResponseWriter, r *http.Request) {
	id := int64(atoi(r.URL.Query().Get("id")))
	if id <= 0 {
		writeErr(w, http.StatusBadRequest, "缺少短信 id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	raw, err := s.adb.MessageDetail(ctx, id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	known, extra := buildFields(raw, smsFieldSpecs)
	sort.SliceStable(extra, func(i, j int) bool { return extra[i].Label < extra[j].Label })

	msg := adb.Message{
		ID:   id,
		Body: raw["body"],
	}
	msg.Address = raw["address"]
	msg.Person = raw["person"]
	msg.Type, _ = atoiErr(raw["type"])
	msg.TypeText = adb.SMSTypeText(msg.Type)
	msg.Read = raw["read"] == "1"
	msg.Date, _ = parseInt64(raw["date"])

	writeJSON(w, map[string]any{
		"id":      id,
		"message": msg,
		"fields":  known,
		"extra":   extra,
	})
}

func (s *Server) handleSMSDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	ids := uniqueIDs(body.IDs)
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "没有要删除的短信")
		return
	}
	if len(ids) > 200 {
		writeErr(w, http.StatusBadRequest, "一次最多删除 200 条")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res := s.adb.DeleteMessages(ctx, ids)

	// 删掉之后列表缓存就不可信了，直接失效
	s.mu.Lock()
	s.smsCache = nil
	s.smsAt = time.Time{}
	s.mu.Unlock()

	out := map[string]any{
		"removed": res.Removed,
		"failed":  []map[string]any{},
	}
	failed := make([]map[string]any, 0, len(res.Failed))
	for id, msg := range res.Failed {
		failed = append(failed, map[string]any{"id": id, "error": msg})
	}
	sort.Slice(failed, func(i, j int) bool { return failed[i]["id"].(int64) < failed[j]["id"].(int64) })
	out["failed"] = failed
	writeJSON(w, out)
}

func uniqueIDs(in []int64) []int64 {
	seen := make(map[int64]bool, len(in))
	out := make([]int64, 0, len(in))
	for _, id := range in {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// ---------- 通话记录 ----------

// loadCalls 读取通话记录并做短时缓存（provider 不支持 projection，一次查询体积较大）。
func (s *Server) loadCalls(ctx context.Context, refresh bool) ([]adb.Call, error) {
	s.mu.Lock()
	if !refresh && len(s.callsCache) > 0 && time.Since(s.callsAt) < 2*time.Minute {
		calls := s.callsCache
		s.mu.Unlock()
		return calls, nil
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	calls, err := s.adb.ListCalls(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.callsCache = calls
	s.callsAt = time.Now()
	s.mu.Unlock()
	return calls, nil
}

func (s *Server) handleCalls(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := strings.ToLower(strings.TrimSpace(q.Get("filter")))
	if filter == "" {
		filter = "all"
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Get("q")))
	limit := clampInt(atoi(q.Get("limit")), 1, 2000, 100)
	offset := clampInt(atoi(q.Get("offset")), 0, 1<<20, 0)

	calls, err := s.loadCalls(r.Context(), q.Get("refresh") == "1")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	filtered := make([]adb.Call, 0, len(calls))
	for _, c := range calls {
		switch filter {
		case "incoming":
			if c.Type != 1 {
				continue
			}
		case "outgoing":
			if c.Type != 2 {
				continue
			}
		case "missed":
			if c.Type != 3 {
				continue
			}
		}
		if keyword != "" &&
			!strings.Contains(strings.ToLower(c.Number), keyword) &&
			!strings.Contains(strings.ToLower(c.Name), keyword) &&
			!strings.Contains(strings.ToLower(c.Location), keyword) {
			continue
		}
		filtered = append(filtered, c)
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
		page = []adb.Call{}
	}

	var in, out, missed, talk int64
	var lastCall int64
	for _, c := range calls {
		switch c.Type {
		case 1:
			in++
		case 2:
			out++
		case 3:
			missed++
		}
		talk += c.Duration
		if c.Date > lastCall {
			lastCall = c.Date
		}
	}

	writeJSON(w, map[string]any{
		"total":    len(calls),
		"filtered": len(filtered),
		"offset":   offset,
		"limit":    limit,
		"items":    page,
		"stats": map[string]any{
			"incoming":     in,
			"outgoing":     out,
			"missed":       missed,
			"talkSeconds":  talk,
			"talkText":     humanDuration(talk),
			"lastCallDate": lastCall,
		},
	})
}

func (s *Server) handleCallDetail(w http.ResponseWriter, r *http.Request) {
	id := int64(atoi(r.URL.Query().Get("id")))
	if id <= 0 {
		writeErr(w, http.StatusBadRequest, "缺少通话记录 id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	raw, err := s.adb.CallDetail(ctx, id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	known, extra := buildFields(raw, callFieldSpecs)
	sort.SliceStable(extra, func(i, j int) bool { return extra[i].Label < extra[j].Label })
	writeJSON(w, map[string]any{"id": id, "fields": known, "extra": extra})
}

func parseInt64(s string) (int64, error) {
	var v int64
	_, err := fmt.Sscan(strings.TrimSpace(s), &v)
	return v, err
}

func atoiErr(s string) (int, error) {
	var v int
	_, err := fmt.Sscan(strings.TrimSpace(s), &v)
	return v, err
}
