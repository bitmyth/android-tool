package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 非视频路径必须在碰 adb 之前就被挡掉（这里没有真实设备，走到 adb 会空指针）
func TestVideoDeleteRejectsNonVideo(t *testing.T) {
	s := &Server{}
	body := `{"paths":["/sdcard/DCIM/Camera/note.txt"]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/media/video/delete", strings.NewReader(body))
	s.handleVideoDelete(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 %d，期望 200（body=%s）", rec.Code, rec.Body.String())
	}
	var res struct {
		OK      bool     `json:"ok"`
		Removed []string `json:"removed"`
		Failed  []struct {
			Path  string `json:"path"`
			Error string `json:"error"`
		} `json:"failed"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析返回失败: %v", err)
	}
	if res.OK || len(res.Removed) != 0 {
		t.Fatalf("不该有任何删除成功: %+v", res)
	}
	if len(res.Failed) != 1 || res.Total != 1 {
		t.Fatalf("期望 1 个失败项、总数 1，实际 %+v", res)
	}
}

func TestVideoDeleteParamValidation(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name string
		body string
		code int
	}{
		{"空列表", `{"paths":[]}`, http.StatusBadRequest},
		{"坏 JSON", `{`, http.StatusBadRequest},
		{"超过 200 个", `{"paths":[` + strings.Repeat(`"/sdcard/a.mp4",`, 201) + `]}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/media/video/delete", strings.NewReader(c.body))
		s.handleVideoDelete(rec, req)
		if rec.Code != c.code {
			t.Fatalf("%s: 状态码 %d，期望 %d（body=%s）", c.name, rec.Code, c.code, rec.Body.String())
		}
	}
}
