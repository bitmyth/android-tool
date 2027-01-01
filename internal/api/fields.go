package api

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// field 是一条可展示的字段：key 原样保留，label 为中文名，value 已格式化。
type field struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// fieldSpec 描述一个已知字段的中文名与取值类型。
type fieldSpec struct {
	key   string
	label string
	kind  string // text / time / bool / smstype / calltype / duration
}

// buildFields 按 specs 顺序输出已知字段，未知字段按原名列在 extra 里。
func buildFields(raw map[string]string, specs []fieldSpec) (known []field, extra []field) {
	used := make(map[string]bool, len(specs))
	for _, sp := range specs {
		used[sp.key] = true
		v, ok := raw[sp.key]
		if !ok {
			continue
		}
		fv := formatField(sp.kind, v)
		if fv == "" && sp.kind == "text" {
			continue
		}
		known = append(known, field{Key: sp.key, Label: sp.label, Value: fv})
	}
	for k, v := range raw {
		if used[k] {
			continue
		}
		if strings.TrimSpace(v) == "" || strings.EqualFold(v, "NULL") || v == "<null>" {
			continue
		}
		extra = append(extra, field{Key: k, Label: k, Value: v})
	}
	return known, extra
}

func formatField(kind, raw string) string {
	v := strings.TrimSpace(raw)
	switch kind {
	case "time":
		ms, err := strconv.ParseInt(v, 10, 64)
		if err != nil || ms <= 0 {
			return ""
		}
		return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
	case "bool":
		switch v {
		case "1", "true":
			return "是"
		case "0", "false":
			return "否"
		}
		return v
	case "smstype":
		n, _ := strconv.Atoi(v)
		t := adb.SMSTypeText(n)
		return fmt.Sprintf("%s（%d）", t, n)
	case "calltype":
		n, _ := strconv.Atoi(v)
		t := adb.CallTypeText(n)
		return fmt.Sprintf("%s（%d）", t, n)
	case "duration":
		sec, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return v
		}
		return humanDuration(sec)
	}
	if strings.EqualFold(v, "NULL") || v == "<null>" {
		return ""
	}
	return v
}

func humanDuration(sec int64) string {
	if sec <= 0 {
		return "未接通"
	}
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	m, s := sec/60, sec%60
	if m < 60 {
		if s == 0 {
			return fmt.Sprintf("%d 分", m)
		}
		return fmt.Sprintf("%d 分 %d 秒", m, s)
	}
	h := m / 60
	return fmt.Sprintf("%d 小时 %d 分", h, m%60)
}

// smsFieldSpecs 覆盖短信 provider 的常见列，其余列按原名追加。
var smsFieldSpecs = []fieldSpec{
	{"_id", "消息 ID", "text"},
	{"thread_id", "会话 ID", "text"},
	{"address", "号码", "text"},
	{"person", "联系人", "text"},
	{"date", "时间", "time"},
	{"date_sent", "发送时间", "time"},
	{"type", "类型", "smstype"},
	{"read", "已读", "bool"},
	{"seen", "已查看", "bool"},
	{"status", "状态码", "text"},
	{"subject", "主题", "text"},
	{"body", "内容", "text"},
	{"service_center", "短信中心", "text"},
	{"locked", "已锁定", "bool"},
	{"error_code", "错误码", "text"},
	{"account", "账户", "text"},
	{"sub_id", "卡槽", "text"},
	{"sim_id", "SIM", "text"},
	{"favorite_date", "收藏时间", "time"},
	{"deleted", "已删除", "bool"},
	{"reply_path_present", "回复路径", "bool"},
	{"creator", "创建者", "text"},
	{"protocol", "协议", "text"},
}

// callFieldSpecs 挑选通话记录里可读的列。
var callFieldSpecs = []fieldSpec{
	{"_id", "记录 ID", "text"},
	{"number", "号码", "text"},
	{"formatted_number", "格式化号码", "text"},
	{"normalized_number", "归一化号码", "text"},
	{"name", "联系人", "text"},
	{"cached_name", "缓存联系人", "text"},
	{"type", "类型", "calltype"},
	{"date", "时间", "time"},
	{"duration", "通话时长", "duration"},
	{"geocoded_location", "归属地", "text"},
	{"countryiso", "国家/地区", "text"},
	{"simid", "SIM", "text"},
	{"subscription_id", "卡槽", "text"},
	{"via_number", "转接号码", "text"},
	{"phone_account_address", "通话账户", "text"},
	{"presentation", "号码显示", "text"},
	{"call_id_name", "来电识别名称", "text"},
	{"is_business_call", "企业号码", "bool"},
	{"block_reason", "拦截原因", "text"},
	{"firewalltype", "防火墙类型", "text"},
	{"missed_reason", "未接原因", "text"},
	{"missed_count", "未接次数", "text"},
	{"closed", "已关闭", "bool"},
	{"last_modified", "最后修改", "time"},
	{"transcription_state", "转写状态", "text"},
}
