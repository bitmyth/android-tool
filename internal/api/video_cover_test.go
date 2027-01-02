package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 参数不合法时必须在碰 adb 之前就返回，否则会空指针或白等几十秒
func TestVideoCoverParamValidation(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name string
		url  string
	}{
		{"无参数", "/api/media/video/cover"},
		{"不是视频文件", "/api/media/video/cover?path=/sdcard/notes.txt"},
		{"空路径带 id 以外什么也没有", "/api/media/video/cover?w=480"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, c.url, nil)
		s.handleVideoCover(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: 状态码 %d，期望 400（body=%s）", c.name, rec.Code, rec.Body.String())
		}
	}
}

func TestWriteCoverHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	data := []byte{0xFF, 0xD8, 0xFF, 0x00}
	writeCover(rec, data)
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc == "" {
		t.Fatal("缺少 Cache-Control，封面每次都要重新取")
	}
	if rec.Body.Len() != len(data) {
		t.Fatalf("写出 %d 字节，期望 %d", rec.Body.Len(), len(data))
	}
}

func TestFirstLine(t *testing.T) {
	if got := firstLine("moov atom not found\nsecond"); got != "moov atom not found" {
		t.Fatalf("firstLine() = %q", got)
	}
	if got := firstLine("only one line"); got != "only one line" {
		t.Fatalf("firstLine() = %q", got)
	}
}
