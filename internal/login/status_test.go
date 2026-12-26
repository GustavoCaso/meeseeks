package login

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchdStateIsRunning(t *testing.T) {
	t.Parallel()

	output := func(state string) string {
		return "gui/501/com.meeseeks = {\n\tactive count = 1\n\ttype = LaunchAgent\n" +
			"\tstate = " + state + "\n\n\tprogram = /usr/local/bin/meeseeks\n" +
			"\tendpoints = {\n\t\tstate = running\n\t}\n}\n"
	}
	tests := map[string]bool{
		output("running"):         true,
		output("not running"):     false,
		output("spawn scheduled"): false,
		"":                        false,
	}
	for text, want := range tests {
		if got := launchdStateIsRunning(text); got != want {
			t.Errorf("launchdStateIsRunning(%q) = %t, want %t", text, got, want)
		}
	}
}

func TestLastErrors(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "meeseeks.error.log")
	if got := lastErrors(path); got != "" {
		t.Fatalf("lastErrors() of a missing log = %q, want nothing", got)
	}

	tests := []struct {
		name, content, want string
	}{
		{name: "blank", content: "\n"},
		{name: "short", content: "one\ntwo\n", want: "one\ntwo"},
		{
			name:    "longer than what is read",
			content: strings.Repeat("old error\n", 10_000) + "1\n2\n3\n4\n5\n",
			want:    "1\n2\n3\n4\n5",
		},
	}
	for _, tt := range tests {
		if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
			t.Fatalf("write log: %v", err)
		}
		want := ""
		if tt.want != "" {
			want = "last lines of " + path + ":\n" + tt.want
		}
		if got := lastErrors(path); got != want {
			t.Errorf("%s: lastErrors() = %q, want %q", tt.name, got, want)
		}
	}
}
