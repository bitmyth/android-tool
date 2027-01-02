package adb

import "testing"

func TestVideoDeletable(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/sdcard/DCIM/Camera/VID_20240101_120000.mp4", true},
		{"/sdcard/Movies/a.mkv", true},
		{"/sdcard/DCIM/Camera/photo.jpg", false},                  // 不是视频
		{"/sdcard/Android/data/com.foo/files/cache/a.mp4", false}, // 应用私有目录
		{"/sdcard/Android/obb/com.foo/a.mp4", false},              // 应用私有目录
		{"/sdcard/DCIM/.thumbnails/a.mp4", false},                 // 隐藏目录
		{"DCIM/Camera/a.mp4", false},                              // 不是绝对路径
		{"/sdcard/DCIM/Camera/", false},                           // 目录本身
	}
	for _, c := range cases {
		if got := VideoDeletable(c.path); got != c.want {
			t.Fatalf("VideoDeletable(%q) = %v，期望 %v", c.path, got, c.want)
		}
	}
}
