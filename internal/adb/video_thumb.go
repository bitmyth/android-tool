package adb

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
)

// VideoThumb 通过 MediaProvider 的缩略图通道取一张视频封面（JPEG）。
// Android 10+ 的 MediaProvider 支持 content://media/external/video/media/<id>/thumbnail，
// 由系统直接解码首帧，比自己拉视频再解帧快得多。
func (a *ADB) VideoThumb(ctx context.Context, volume string, id int64) ([]byte, error) {
	if id <= 0 {
		return nil, fmt.Errorf("无效的视频 id")
	}
	if volume == "" {
		volume = "external"
	}
	uri := "content://media/" + volume + "/video/media/" + strconv.FormatInt(id, 10) + "/thumbnail"
	rc, err := a.ExecOut(ctx, "content read --uri "+shq(uri)+" 2>/dev/null")
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(rc, 16<<20)); err != nil && buf.Len() == 0 {
		return nil, err
	}
	data := buf.Bytes()
	if !looksLikeImage(data) {
		return nil, fmt.Errorf("视频 %d 没有可用封面（系统未生成缩略图）", id)
	}
	return data, nil
}

// looksLikeImage 只做文件头判断，避免把错误输出当成图片返回。
func looksLikeImage(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	if b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF { // JPEG
		return true
	}
	if b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G' { // PNG
		return true
	}
	return false
}
