package login

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
