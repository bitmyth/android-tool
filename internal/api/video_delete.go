package api

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// handleVideoDelete 删除手机上的视频（不可恢复）。
// 有媒体库 _id 时优先用 MediaStore 的 delete：行和文件一起消失，列表不会残留幽灵条目；
// 拿不到 id（目录扫描兜底出来的）就退回 rm。
func (s *Server) handleVideoDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要删除的视频")
		return
	}
	if len(req.Paths) > 200 {
		writeErr(w, http.StatusBadRequest, "一次最多删除 200 个视频")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	type failure struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	removed := make([]string, 0, len(req.Paths))
	failures := make([]failure, 0)
	seen := map[string]bool{}

	// stream=1 时边删边推 NDJSON 进度，前端就能显示进度条
	var st *streamer
	if r.URL.Query().Get("stream") == "1" {
		st = newStreamer(w)
		st.log(fmt.Sprintf("开始删除 %d 个视频（不可恢复）", len(req.Paths)))
	}
	total := len(req.Paths)
	n := 0

	for _, raw := range req.Paths {
		p := strings.TrimSpace(raw)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		n++

		// 只删视频目录下的视频文件，避免误删系统文件或应用数据
		if !adb.IsVideoPath(p) || !adb.VideoDeletable(p) {
			failures = append(failures, failure{Path: p, Error: "不在可删除范围内的视频文件，已跳过"})
			if st != nil {
				st.log("跳过 " + path.Base(p) + "：不在可删除范围")
				st.progress(n, total, "")
			}
			continue
		}
		item, _ := s.videos.Item(p, 0)
		if err := s.deleteOneVideo(ctx, p, item); err != nil {
			failures = append(failures, failure{Path: p, Error: err.Error()})
			if st != nil {
				st.log("失败 " + path.Base(p) + "：" + err.Error())
				st.progress(n, total, "")
			}
			continue
		}
		removed = append(removed, p)
		s.dropVideoCover(item)
		if st != nil {
			st.progress(n, total, path.Base(p))
		}
	}

	s.videos.Forget(removed)
	res := map[string]any{
		"ok":      len(removed) > 0,
		"removed": removed,
		"failed":  failures,
		"total":   total,
	}
	if st != nil {
		st.done(res)
		return
	}
	writeJSON(w, res)
}

// dropVideoCover 清掉该视频已经缓存的封面（列表和播放器都用 w=480）。
func (s *Server) dropVideoCover(it adb.VideoItem) {
	for _, w := range []int{320, 480, 640, 960} {
		s.thumbs.Remove(fmt.Sprintf("vcover|%d|%s|%d|%d", it.ID, it.Path, it.Mtime, w))
		s.thumbs.Remove(fmt.Sprintf("vcover|0|%s|%d|%d", it.Path, it.Mtime, w))
	}
}

// shqRemote 给 content URI 加单引号，避免 shell 把 : 和 / 当特殊字符。
func shqRemote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// deleteOneVideo 删除一个视频文件。有媒体库 id 时走 MediaStore 的 delete
// （行和文件一起消失，列表不会残留幽灵条目），否则退回 rm。
func (s *Server) deleteOneVideo(ctx context.Context, p string, item adb.VideoItem) error {
	if item.ID > 0 {
		uri := fmt.Sprintf("content://media/external/video/media/%d", item.ID)
		if _, err := s.adb.Shell(ctx, "content delete --uri "+shqRemote(uri)); err == nil {
			if size, mtime := s.adb.Stat(ctx, p); size <= 0 && mtime <= 0 {
				return nil
			}
		}
	}
	return s.adb.Remove(ctx, []string{p})
}
