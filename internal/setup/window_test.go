package setup

import (
	"testing"
	"time"
)

func TestParseWindow(t *testing.T) {
	cases := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{" 10m ", 10 * time.Minute, false},
		{"24h", 24 * time.Hour, false},
		{"abc", 0, true},
		{"10", 0, true},
		{"-5m", 0, true},
		{"1ns", 0, true},
		{"25h", 0, true},
	}
	for _, tc := range cases {
		got, err := ParseWindow(tc.raw)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("ParseWindow(%q) = %v, %v; want %v, err=%v", tc.raw, got, err, tc.want, tc.wantErr)
		}
	}
}
