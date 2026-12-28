package tab

import (
	"errors"

	"github.com/GustavoCaso/meeseeks/internal/api"
)

func getPanelsWidth(width int) (int, int) {
	rightPanel := (width * 3 / 4)
	return width - rightPanel, rightPanel
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

func responseError(resp *api.Response, err error) error {
	if err != nil {
		return err
	}
	if resp == nil {
		return errors.New("empty response from daemon")
	}
	if !resp.Success {
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		return errors.New("daemon refused request")
	}
	return nil
}
