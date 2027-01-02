package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// syncState 记录一台手机上次同步到哪一刻，用来只拉新增的照片/视频。
type syncState struct {
	PhotosAt int64  `json:"photosAt"` // 秒
	VideosAt int64  `json:"videosAt"`
	LastRun  string `json:"lastRun"`
	PhotoCnt int    `json:"photoCount"`
	VideoCnt int    `json:"videoCount"`
}

func (s *Server) syncFile() string {
	serial := s.adb.Serial()
	if serial == "" {
		serial = "unknown"
	}
	serial = strings.NewReplacer("/", "_", ":", "_", " ", "_").Replace(serial)
	return filepath.Join(s.cfg.DataDir, "sync", serial+".json")
}

func (s *Server) loadSync() syncState {
	var st syncState
	b, err := os.ReadFile(s.syncFile())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(b, &st)
	return st
}

func (s *Server) saveSync(st syncState) error {
	f := s.syncFile()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(f, b, 0o644)
}

// handleSyncState 返回上次同步的时间点与新增数量。
func (s *Server) handleSyncState(w http.ResponseWriter, r *http.Request) {
	st := s.loadSync()
	newPhotos, newVideos := 0, 0
	photos := s.media.Cached()
	if len(photos) == 0 {
		photos, _, _ = s.media.Photos(r.Context(), false)
	}
	for _, p := range photos {
		if p.Mtime > st.PhotosAt {
			newPhotos++
		}
	}
	videos := s.videos.Cached()
	if len(videos) == 0 {
		videos, _, _ = s.videos.Videos(r.Context(), false)
	}
	for _, v := range videos {
		if v.Mtime > st.VideosAt {
			newVideos++
		}
	}
	writeJSON(w, map[string]any{
		"photosAt":    st.PhotosAt,
		"videosAt":    st.VideosAt,
		"lastRun":     st.LastRun,
		"photoCount":  st.PhotoCnt,
		"videoCount":  st.VideoCnt,
		"newPhotos":   newPhotos,
		"newVideos":   newVideos,
		"totalPhotos": len(photos),
		"totalVideos": len(videos),
	})
}

// handleSyncRun 只拉上次同步之后新增的照片/视频，边拉边推进度。
func (s *Server) handleSyncRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Photos bool `json:"photos"`
		Videos bool `json:"videos"`
		Reset  bool `json:"reset"`
	}
	if err := readJSON(r, &req); err != nil && err.Error() != "EOF" {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if !req.Photos && !req.Videos {
		req.Photos, req.Videos = true, true
	}

	st := s.loadSync()
	if req.Reset {
		st.PhotosAt, st.VideosAt = 0, 0
	}

	dest := "pulls/sync-" + time.Now().Format("20060102-150405")
	destAbs, err := s.ensureData(dest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	stream := newStreamer(w)
	stream.log("增量同步开始，目标目录 " + destAbs)

	var paths []string
	var maxPhotoMtime, maxVideoMtime int64 = st.PhotosAt, st.VideosAt
	photoAdd, videoAdd := 0, 0
	if req.Photos {
		// 同步一定要新扫一遍，否则列表缓存里看不到刚拍的照片
		items, _, _ := s.media.Photos(r.Context(), true)
		n := 0
		for _, p := range items {
			if p.Mtime > st.PhotosAt {
				paths = append(paths, p.Path)
				n++
				if p.Mtime > maxPhotoMtime {
					maxPhotoMtime = p.Mtime
				}
			}
		}
		photoAdd = n
		stream.log(fmt.Sprintf("照片：%d 张新增（自 %s）", n, sinceText(st.PhotosAt)))
	}
	if req.Videos {
		items, _, _ := s.videos.Videos(r.Context(), true)
		n := 0
		for _, v := range items {
			if v.Mtime > st.VideosAt {
				paths = append(paths, path.Join(path.Dir(v.Path), v.Name))
				n++
				if v.Mtime > maxVideoMtime {
					maxVideoMtime = v.Mtime
				}
			}
		}
		videoAdd = n
		stream.log(fmt.Sprintf("视频：%d 个新增（自 %s）", n, sinceText(st.VideosAt)))
	}

	res := map[string]any{"dir": destAbs, "done": 0, "failed": 0, "total": 0, "photoCount": photoAdd, "videoCount": videoAdd}
	if len(paths) == 0 {
		stream.log("没有新增的文件，手机和电脑已经同步")
		stream.done(res)
		return
	}

	done, failed, lastErr := s.pullMany(r.Context(), stream, paths, destAbs)
	res["done"], res["failed"], res["total"] = done, failed, len(paths)
	if lastErr != "" {
		res["lastError"] = lastErr
		// 有失败时不推进时间点，下次还能重试
		st.LastRun = time.Now().Format(time.RFC3339)
		_ = s.saveSync(st)
	} else {
		st.PhotosAt, st.VideosAt = maxPhotoMtime, maxVideoMtime
		st.LastRun = time.Now().Format(time.RFC3339)
		st.PhotoCnt = len(s.media.Cached())
		st.VideoCnt = len(s.videos.Cached())
		_ = s.saveSync(st)
	}
	stream.log(fmt.Sprintf("同步完成：成功 %d 个，失败 %d 个", done, failed))
	stream.done(res)
}

// handleSyncReset 把同步点清空，下次就是全量。
func (s *Server) handleSyncReset(w http.ResponseWriter, r *http.Request) {
	_ = s.saveSync(syncState{LastRun: ""})
	writeJSON(w, map[string]any{"ok": true})
}

func sinceText(sec int64) string {
	if sec <= 0 {
		return "从未同步"
	}
	return time.Unix(sec, 0).Format("2006-01-02 15:04")
}
