package config

import (
	"strings"
	"testing"
	"time"
)

const oneProgram = "programs:\n  - name: job\n    command: echo\n"

func TestStorageSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		block string
		want  StorageSettings
	}{
		{
			name: "no storage block",
			want: StorageSettings{Type: "memory", MaxRecordsPerProgram: 1000},
		},
		{
			name:  "memory defaults",
			block: "storage:\n  type: memory\n",
			want:  StorageSettings{Type: "memory", MaxRecordsPerProgram: 1000},
		},
		{
			name:  "sqlite defaults",
			block: "storage:\n  type: sqlite\n",
			want:  StorageSettings{Type: "sqlite", MaxAge: 2160 * time.Hour},
		},
		{
			name:  "zero means no limit",
			block: "storage:\n  type: sqlite\n  max_age: 0\n  max_records_per_program: 0\n",
			want:  StorageSettings{Type: "sqlite"},
		},
		{
			name:  "zero removes the memory limit",
			block: "storage:\n  max_records_per_program: 0\n",
			want:  StorageSettings{Type: "memory"},
		},
		{
			name:  "explicit limits",
			block: "storage:\n  type: sqlite\n  max_age: 24h\n  max_records_per_program: 50\n",
			want: StorageSettings{
				Type: "sqlite", MaxAge: 24 * time.Hour, MaxRecordsPerProgram: 50,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := Parse([]byte(oneProgram+tt.block), ".yaml")
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			got, err := cfg.Storage.Settings()
			if err != nil {
				t.Fatalf("Settings() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Settings() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParse_RejectsInvalidStorage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		block string
		want  string
	}{
		{
			name:  "unknown type",
			block: "storage:\n  type: redis\n",
			want:  `invalid storage type "redis" (supported: memory, sqlite)`,
		},
		{
			name:  "age without a unit",
			block: "storage:\n  max_age: 90\n",
			want:  "invalid storage max_age",
		},
		{
			name:  "negative age",
			block: "storage:\n  max_age: -1h\n",
			want:  `invalid storage max_age: duration "-1h" must be zero or greater`,
		},
		{
			name:  "negative record limit",
			block: "storage:\n  max_records_per_program: -1\n",
			want:  "invalid storage max_records_per_program: -1 must be zero or greater",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Parse([]byte(oneProgram+tt.block), ".yaml")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
