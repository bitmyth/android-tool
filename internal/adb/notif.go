package adb

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Notification 是一条当前挂在通知栏里的通知（来自 dumpsys notification）。
type Notification struct {
	Key      string `json:"key"`
	Package  string `json:"package"`
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Channel  string `json:"channel"`
	Flags    string `json:"flags"`
	When     int64  `json:"when"` // 毫秒
	UID      int    `json:"uid"`
	Ongoing  bool   `json:"ongoing"`
	Summary  bool   `json:"summary"`
	GroupKey string `json:"groupKey"`
}

// 只把需要的几行拉回来，dumpsys notification 全量有 5 万行，整份传回来太浪费。
const notifCmd = `dumpsys notification --noredact 2>/dev/null | grep -E "NotificationRecord\(|android\.title=|android\.text=|tickerText=|when=|^ *flags=|^ *groupKey=|^ *uid="`

var (
	notifHeadRe = regexp.MustCompile(`NotificationRecord\(0x[0-9a-f]+: pkg=([^ ]+) user=[^ ]+ id=(-?\d+) tag=(\S+) importance=\d+ key=([^ ]+)`)
	notifChanRe = regexp.MustCompile(`Notification\(channel=([^ |]+)`)
)

// Notifications 读取当前活动通知，按时间从新到旧排。
func (a *ADB) Notifications(ctx context.Context) ([]Notification, error) {
	out, err := a.Shell(ctx, notifCmd)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, err
	}
	return ParseNotifications(out), nil
}

// ParseNotifications 解析过滤后的 dumpsys 片段。
func ParseNotifications(out string) []Notification {
	var list []Notification
	var cur *Notification
	flush := func() {
		if cur == nil {
			return
		}
		if cur.Title == "" && cur.Text == "" {
			cur = nil
			return
		}
		cur.Title = cleanNotifText(cur.Title)
		cur.Text = cleanNotifText(cur.Text)
		if cur.Key == "" {
			cur.Key = cur.Package + "|" + strconv.FormatInt(cur.ID, 10)
		}
		list = append(list, *cur)
		cur = nil
	}

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "NotificationRecord(") {
			flush()
			m := notifHeadRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			id, _ := strconv.ParseInt(m[2], 10, 64)
			n := Notification{Package: m[1], ID: id, Key: m[4]}
			if cm := notifChanRe.FindStringSubmatch(line); cm != nil {
				if ch := strings.TrimSpace(cm[1]); !strings.ContainsAny(ch, "=|/") {
					n.Channel = ch
				}
			}
			cur = &n
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "android.title="):
			cur.Title = strings.TrimPrefix(line, "android.title=")
		case strings.HasPrefix(line, "android.text="):
			cur.Text = strings.TrimPrefix(line, "android.text=")
		case strings.HasPrefix(line, "tickerText="):
			if cur.Text == "" {
				cur.Text = strings.TrimPrefix(line, "tickerText=")
			}
		case strings.HasPrefix(line, "when="):
			v := strings.SplitN(strings.TrimPrefix(line, "when="), "/", 2)[0]
			if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
				cur.When = ms
			}
		case strings.HasPrefix(line, "flags="):
			cur.Flags = strings.TrimPrefix(line, "flags=")
			cur.Ongoing = strings.Contains(cur.Flags, "ONGOING") || strings.Contains(cur.Flags, "FOREGROUND_SERVICE")
		case strings.HasPrefix(line, "groupKey="):
			cur.GroupKey = strings.TrimPrefix(line, "groupKey=")
			cur.Summary = strings.Contains(cur.GroupKey, "g:")
		case strings.HasPrefix(line, "uid="):
			if cur.UID == 0 {
				cur.UID = parseInt(line)
			}
		}
	}
	flush()

	sort.SliceStable(list, func(i, j int) bool { return list[i].When > list[j].When })
	return list
}

// cleanNotifText 把 "String (xxx)" / "SpannableString (xxx)" 还原成纯文本。
func cleanNotifText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "null" || s == "None" {
		return ""
	}
	if idx := strings.Index(s, " ("); idx > 0 {
		s = s[idx+2:]
		s = strings.TrimSuffix(strings.TrimSpace(s), ")")
	}
	return strings.Join(strings.Fields(s), " ")
}

// notifAge 仅用于给前端做相对时间提示。
func notifAge(n Notification, now time.Time) string {
	if n.When <= 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(n.When))
	if d < 0 {
		return "刚刚"
	}
	return humanDuration(d)
}
