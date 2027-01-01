package adb

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Call 是一条通话记录。
type Call struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	Name        string `json:"name,omitempty"`
	Date        int64  `json:"date"`     // 毫秒时间戳
	Duration    int64  `json:"duration"` // 通话时长（秒）
	Type        int    `json:"type"`     // 1 呼入 2 呼出 3 未接 4 语音信箱 5 拒接 6 拦截 7 外部接听
	TypeText    string `json:"typeText"`
	Location    string `json:"location,omitempty"`
	SIM         string `json:"sim,omitempty"`
	MissedCount int    `json:"missedCount,omitempty"`
}

// CallTypeText 把通话类型编号转成中文。
func CallTypeText(t int) string {
	switch t {
	case 1:
		return "呼入"
	case 2:
		return "呼出"
	case 3:
		return "未接"
	case 4:
		return "语音信箱"
	case 5:
		return "拒接"
	case 6:
		return "已拦截"
	case 7:
		return "外部接听"
	}
	return "其他"
}

// SMSTypeText 把短信类型编号转成中文。
func SMSTypeText(t int) string { return smsTypeText(t) }

// ListCalls 读取通话记录，按时间倒序返回。
// 部分 ROM 的 call_log provider 不接受自定义 projection，这里查全字段再挑需要的列。
func (a *ADB) ListCalls(ctx context.Context) ([]Call, error) {
	out, err := a.Shell(ctx, `content query --uri content://call_log/calls --sort "date DESC"`)
	rows := ParseContentRows(out)
	if len(rows) == 0 && err != nil {
		return nil, fmt.Errorf("读取通话记录失败（部分系统需要通话记录授权）: %w", err)
	}

	calls := make([]Call, 0, len(rows))
	for _, row := range rows {
		c := Call{
			Number:   cleanValue(row["number"]),
			Name:     cleanValue(row["name"]),
			Location: cleanValue(row["geocoded_location"]),
		}
		c.ID, _ = strconv.ParseInt(row["_id"], 10, 64)
		c.Date, _ = strconv.ParseInt(row["date"], 10, 64)
		c.Duration, _ = strconv.ParseInt(row["duration"], 10, 64)
		c.Type, _ = strconv.Atoi(row["type"])
		c.TypeText = CallTypeText(c.Type)
		if n, _ := strconv.Atoi(row["missed_count"]); n > 1 {
			c.MissedCount = n
		}
		if sim := cleanValue(row["simid"]); sim != "" {
			c.SIM = "SIM " + sim
		}
		if c.Name == "" {
			if cn := cleanValue(row["cached_name"]); cn != "" {
				c.Name = cn
			}
		}
		if c.Number == "" {
			if c.Name != "" {
				c.Number = "联系人 " + c.Name
			} else {
				c.Number = "未知号码"
			}
		}
		calls = append(calls, c)
	}
	sort.SliceStable(calls, func(i, j int) bool { return calls[i].Date > calls[j].Date })
	return calls, nil
}

// CallDetail 读取单条通话记录的全部字段。
func (a *ADB) CallDetail(ctx context.Context, id int64) (map[string]string, error) {
	out, err := a.Shell(ctx, fmt.Sprintf(`content query --uri content://call_log/calls/%d`, id))
	rows := ParseContentRows(out)
	if len(rows) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("通话记录 %d 不存在", id)
	}
	return rows[0], nil
}

// cleanValue 把 provider 里的 NULL 之类占位值统一成空串。
func cleanValue(v string) string {
	switch strings.TrimSpace(v) {
	case "", "NULL", "null", "<null>":
		return ""
	}
	return strings.TrimSpace(v)
}
