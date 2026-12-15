package download

import (
	"testing"
	"time"
)

func TestFormatSpeed(t *testing.T) {
	cases := []struct {
		bps  int64
		want string
	}{
		{0, "—"},
		{512, "512 B/s"},
		{1536, "1.5 KB/s"},
		{8 * 1024 * 1024, "8.0 MB/s"},
		{2 * 1024 * 1024 * 1024, "2.00 GB/s"},
	}
	for _, tc := range cases {
		if got := FormatSpeed(tc.bps); got != tc.want {
			t.Fatalf("FormatSpeed(%d) = %q, want %q", tc.bps, got, tc.want)
		}
	}
}

func TestFormatETA(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "—"},
		{500 * time.Millisecond, "1 秒"},
		{12 * time.Second, "12 秒"},
		{72 * time.Second, "1 分 12 秒"},
		{2 * time.Minute, "2 分钟"},
		{time.Hour + 5*time.Minute, "1 小时 5 分"},
	}
	for _, tc := range cases {
		if got := FormatETA(tc.d); got != tc.want {
			t.Fatalf("FormatETA(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}
