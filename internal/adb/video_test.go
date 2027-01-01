package adb

import "testing"

func TestParseVideoRows(t *testing.T) {
	out := "" +
		"Row: 0 _id=1000115356, _data=/storage/emulated/0/DCIM/Camera/VID_1.mp4, duration=5442, width=1080, height=1440, _size=8576045, date_modified=1722400000, bucket_display_name=Camera\n" +
		"Row: 1 _id=1000002454, _data=/storage/emulated/999/Pictures/WeiXin/wx_2.mp4, duration=11466, width=1280, height=720, _size=2537783, date_modified=1707553573, bucket_display_name=WeiXin\n" +
		"Row: 2 _id=9, _data=/sdcard/DCIM/Camera/cover.jpg, duration=0, _size=10\n" +
		"noise line\n"

	items := parseVideoRows(out)
	if len(items) != 2 {
		t.Fatalf("应只保留 2 个视频（jpg 要过滤掉），got %d", len(items))
	}
	a, b := items[0], items[1]
	if a.Path != "/sdcard/DCIM/Camera/VID_1.mp4" {
		t.Fatalf("/storage/emulated/0 应归一化成 /sdcard：%s", a.Path)
	}
	if a.ID != 1000115356 || a.Size != 8576045 || a.Duration != 5442 || a.Width != 1080 || a.Height != 1440 {
		t.Fatalf("字段解析不对：%+v", a)
	}
	if a.Name != "VID_1.mp4" || a.Ext != ".mp4" || a.Bucket != "Camera" {
		t.Fatalf("名称/扩展名/分组不对：%+v", a)
	}
	if b.Path != "/storage/emulated/999/Pictures/WeiXin/wx_2.mp4" || b.Bucket != "WeiXin" {
		t.Fatalf("其他用户的路径应原样保留：%+v", b)
	}
	// 按修改时间倒序
	if a.Mtime <= b.Mtime {
		t.Fatalf("应按 mtime 倒序，got %d / %d", a.Mtime, b.Mtime)
	}
}

func TestGroupVideoBuckets(t *testing.T) {
	items := []VideoItem{
		{Bucket: "Camera"}, {Bucket: "Camera"}, {Bucket: "WeiXin"},
	}
	got := GroupVideoBuckets(items)
	if len(got) != 2 || got[0].Name != "Camera" || got[0].Count != 2 || got[1].Name != "WeiXin" {
		t.Fatalf("分组统计不对：%+v", got)
	}
}

func TestIsVideoPath(t *testing.T) {
	for _, p := range []string{"/sdcard/DCIM/Camera/a.mp4", "/storage/emulated/999/x/b.MOV", "/sdcard/a.mkv"} {
		if !IsVideoPath(p) {
			t.Fatalf("%s 应判定为视频", p)
		}
	}
	for _, p := range []string{"/sdcard/DCIM/Camera/a.jpg", "relative.mp4", ""} {
		if IsVideoPath(p) {
			t.Fatalf("%s 不应判定为视频", p)
		}
	}
}
