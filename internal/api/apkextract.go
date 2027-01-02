package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// handleAPKExtract 把选中应用的 apk 从手机提取到电脑（含 split apk），带进度流。
func (s *Server) handleAPKExtract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Packages []string `json:"packages"`
		Dest     string   `json:"dest"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	pkgs := make([]string, 0, len(req.Packages))
	seen := map[string]bool{}
	for _, p := range req.Packages {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择要提取的应用")
		return
	}

	dest := req.Dest
	if dest == "" {
		dest = "pulls/apks-" + time.Now().Format("20060102-150405")
	}
	destAbs, err := s.ensureData(dest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	st := newStreamer(w)
	st.log(fmt.Sprintf("开始提取 %d 个应用的 apk 到 %s", len(pkgs), destAbs))

	var files []string
	var failures []map[string]string
	total := len(pkgs)
	for i, pkg := range pkgs {
		if r.Context().Err() != nil {
			st.log("已中断")
			break
		}
		paths, err := s.adb.APKPaths(r.Context(), pkg)
		if err != nil {
			failures = append(failures, map[string]string{"package": pkg, "error": err.Error()})
			st.log("跳过 " + pkg + "：" + err.Error())
			st.progress(i+1, total, pkg)
			continue
		}
		for _, remote := range paths {
			local := filepath.Join(destAbs, adb.APKFileName(pkg, remote))
			if err := s.adb.Pull(r.Context(), remote, local); err != nil {
				failures = append(failures, map[string]string{"package": pkg, "error": err.Error()})
				st.log("拉取失败 " + pkg + "：" + err.Error())
				continue
			}
			files = append(files, local)
		}
		st.progress(i+1, total, pkg)
	}

	size := int64(0)
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			size += fi.Size()
		}
	}
	res := map[string]any{"dir": destAbs, "files": len(files), "size": size, "total": total, "failed": failures}
	if len(failures) > 0 {
		st.log(fmt.Sprintf("完成：%d 个文件，%d 个失败", len(files), len(failures)))
	} else {
		st.log(fmt.Sprintf("完成：%d 个文件，共 %s", len(files), humanSize(size)))
	}
	st.done(res)
}
