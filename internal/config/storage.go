package config

import (
	"fmt"
	"time"
)

// The values of the storage type.
const (
	StorageMemory = "memory"
	StorageSQLite = "sqlite"
)

const (
	defaultSQLiteMaxAge            = 90 * 24 * time.Hour
	defaultMemoryRecordsPerProgram = 1000
)

// StorageConfig is the storage block: where run records are kept, and for how long.
type StorageConfig struct {
	Type string `yaml:"type,omitempty" json:"type,omitempty"`
	// MaxAge is a duration. It is empty when unset, because "0" means no limit.
	MaxAge string `yaml:"max_age,omitempty" json:"max_age,omitempty"`
	// MaxRecordsPerProgram is nil when unset, because 0 means no limit.
	MaxRecordsPerProgram *int `yaml:"max_records_per_program,omitempty" json:"max_records_per_program,omitempty"`
}

// StorageSettings is a StorageConfig with every default filled in. Zero limits
// mean no limit.
type StorageSettings struct {
	Type                 string
	MaxAge               time.Duration
	MaxRecordsPerProgram int
}

// Settings validates the storage block and fills in the defaults of its type.
func (sc StorageConfig) Settings() (StorageSettings, error) {
	var settings StorageSettings

	switch sc.Type {
	case "", StorageMemory:
		settings.Type = StorageMemory
		settings.MaxRecordsPerProgram = defaultMemoryRecordsPerProgram
	case StorageSQLite:
		settings.Type = StorageSQLite
		settings.MaxAge = defaultSQLiteMaxAge
	default:
		return StorageSettings{}, fmt.Errorf(
			"invalid storage type %q (supported: %s, %s)", sc.Type, StorageMemory, StorageSQLite)
	}

	if sc.MaxAge != "" {
		maxAge, err := time.ParseDuration(sc.MaxAge)
		if err != nil {
			return StorageSettings{}, fmt.Errorf("invalid storage max_age: %w", err)
		}
		if maxAge < 0 {
			return StorageSettings{}, fmt.Errorf(
				"invalid storage max_age: duration %q must be zero or greater", sc.MaxAge)
		}
		settings.MaxAge = maxAge
	}

	if sc.MaxRecordsPerProgram != nil {
		if *sc.MaxRecordsPerProgram < 0 {
			return StorageSettings{}, fmt.Errorf(
				"invalid storage max_records_per_program: %d must be zero or greater",
				*sc.MaxRecordsPerProgram)
		}
		settings.MaxRecordsPerProgram = *sc.MaxRecordsPerProgram
	}

	return settings, nil
}
