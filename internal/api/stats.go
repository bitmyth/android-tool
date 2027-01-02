package api

import (
	"net/http"
)

// handleStats 返回一次实时性能采样（CPU / 内存 / 温度 / 电池 / 进程 / 存储）。
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if s.adb.Serial() == "" {
		if _, err := s.adb.Devices(r.Context()); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "没有可用设备")
			return
		}
	}
	st, err := s.adb.Stats(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取性能数据失败："+err.Error())
		return
	}
	writeJSON(w, st)
}
