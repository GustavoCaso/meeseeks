package format

import (
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	t.Parallel()

	tests := map[uint64]string{
		0:                    "0 B",
		1023:                 "1023 B",
		1024:                 "1.0 KB",
		1536 * 1024:          "1.5 MB",
		3 << 30:              "3.0 GB",
		18446744073709551615: "16.0 EB",
	}
	for size, expected := range tests {
		if got := Bytes(size); got != expected {
			t.Errorf("Bytes(%d) = %q, expected %q", size, got, expected)
		}
	}
}

func TestPercent(t *testing.T) {
	t.Parallel()

	if got := Percent(123.456); got != "123.5%" {
		t.Errorf("unexpected percentage %q", got)
	}
}

func TestDuration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		duration time.Duration
		expected string
	}{
		{0, "0s"},
		{1500 * time.Microsecond, "2ms"},
		{2345 * time.Millisecond, "2.3s"},
		{61*time.Second + time.Millisecond, "1m1s"},
		{50*time.Hour + 3*time.Minute, "2d2h3m0s"},
		{47*time.Hour + 59*time.Minute + 50*time.Second, "2d0s"},
	}
	for _, tt := range tests {
		if got := Duration(tt.duration); got != tt.expected {
			t.Errorf("Duration(%d) = %q, expected %q", tt.duration, got, tt.expected)
		}
	}
}
