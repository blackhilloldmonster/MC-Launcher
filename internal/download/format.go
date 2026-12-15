package download

import (
	"fmt"
	"time"
)

// FormatSpeed renders bytes per second for the launcher UI.
func FormatSpeed(bytesPerSecond int64) string {
	if bytesPerSecond <= 0 {
		return "—"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bytesPerSecond >= gb:
		return fmt.Sprintf("%.2f GB/s", float64(bytesPerSecond)/float64(gb))
	case bytesPerSecond >= mb:
		return fmt.Sprintf("%.1f MB/s", float64(bytesPerSecond)/float64(mb))
	case bytesPerSecond >= kb:
		return fmt.Sprintf("%.1f KB/s", float64(bytesPerSecond)/float64(kb))
	default:
		return fmt.Sprintf("%d B/s", bytesPerSecond)
	}
}

// FormatETA renders a remaining duration for the launcher UI.
func FormatETA(remaining time.Duration) string {
	if remaining <= 0 {
		return "—"
	}
	seconds := int64(remaining.Round(time.Second) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	minutes := seconds / 60
	seconds %= 60
	if minutes < 60 {
		if seconds == 0 {
			return fmt.Sprintf("%d 分钟", minutes)
		}
		return fmt.Sprintf("%d 分 %d 秒", minutes, seconds)
	}
	hours := minutes / 60
	minutes %= 60
	if minutes == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分", hours, minutes)
}
