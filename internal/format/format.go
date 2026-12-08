// Package format renders program metrics for display.
package format

import (
	"fmt"
	"time"
)

const (
	bytesPerUnit = 1024
	byteUnits    = "KMGTPE"
	day          = 24 * time.Hour
)

// Bytes renders a size with a binary unit, such as "12.3 MB".
func Bytes(size uint64) string {
	if size < bytesPerUnit {
		return fmt.Sprintf("%d B", size)
	}

	value := float64(size) / bytesPerUnit
	unit := 0
	for value >= bytesPerUnit && unit < len(byteUnits)-1 {
		value /= bytesPerUnit
		unit++
	}
	return fmt.Sprintf("%.1f %cB", value, byteUnits[unit])
}

// Percent renders a percentage with one decimal.
func Percent(value float64) string {
	return fmt.Sprintf("%.1f%%", value)
}

// Duration renders a duration rounded to a precision that suits its length.
func Duration(d time.Duration) string {
	switch {
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	case d < day:
		return d.Round(time.Second).String()
	default:
		d = d.Round(time.Minute)
		return fmt.Sprintf("%dd%s", d/day, d%day)
	}
}
