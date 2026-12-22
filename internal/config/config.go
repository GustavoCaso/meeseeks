package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Programs []ProgramConfig `yaml:"programs"          json:"programs"`
	Storage  StorageConfig   `yaml:"storage,omitempty" json:"storage,omitzero"`
}

type ProgramConfig struct {
	Name                  string   `yaml:"name"                               json:"name"`
	Command               string   `yaml:"command"                            json:"command"`
	Args                  []string `yaml:"args,omitempty"                     json:"args,omitempty"`
	Env                   []string `yaml:"env,omitempty"                      json:"env,omitempty"`
	Interval              string   `yaml:"interval,omitempty"                 json:"interval,omitempty"`
	InitialDelay          string   `yaml:"initial_delay,omitempty"            json:"initial_delay,omitempty"`
	RetryCount            int      `yaml:"retry_count,omitempty"              json:"retry_count,omitempty"`
	RetryDelay            string   `yaml:"retry_delay,omitempty"              json:"retry_delay,omitempty"`
	Deadline              string   `yaml:"deadline,omitempty"                 json:"deadline,omitempty"`
	KillGrace             string   `yaml:"kill_grace,omitempty"               json:"kill_grace,omitempty"`
	KeepStdinOpen         bool     `yaml:"keep_stdin_open,omitempty"          json:"keep_stdin_open,omitempty"`
	Stdout                string   `yaml:"stdout,omitempty"                   json:"stdout,omitempty"`
	Stderr                string   `yaml:"stderr,omitempty"                   json:"stderr,omitempty"`
	BufferSizeLimit       string   `yaml:"buffer_size_limit,omitempty"        json:"buffer_size_limit,omitempty"`
	OnSuccessCallback     string   `yaml:"on_success_callback,omitempty"      json:"on_success_callback,omitempty"`
	OnFailureCallback     string   `yaml:"on_failure_callback,omitempty"      json:"on_failure_callback,omitempty"`
	OnSuccessCallbackArgs []string `yaml:"on_success_callback_args,omitempty" json:"on_success_callback_args,omitempty"`
	OnFailureCallbackArgs []string `yaml:"on_failure_callback_args,omitempty" json:"on_failure_callback_args,omitempty"`
}

func (pc *ProgramConfig) GetInterval() (time.Duration, error) {
	if pc.Interval == "" {
		return 0, nil
	}
	return time.ParseDuration(pc.Interval)
}

func (pc *ProgramConfig) GetRetryDelay() (time.Duration, error) {
	if pc.RetryDelay == "" {
		return 0, nil
	}
	return time.ParseDuration(pc.RetryDelay)
}

func (pc *ProgramConfig) GetDeadline() (time.Duration, error) {
	if pc.Deadline == "" {
		return 0, nil
	}
	return time.ParseDuration(pc.Deadline)
}

// GetKillGrace returns the configured SIGTERM to SIGKILL grace period.
// Callers should check for an empty KillGrace to distinguish unset from zero.
func (pc *ProgramConfig) GetKillGrace() (time.Duration, error) {
	if pc.KillGrace == "" {
		return 0, nil
	}
	grace, err := time.ParseDuration(pc.KillGrace)
	if err != nil {
		return 0, err
	}
	if grace < 0 {
		return 0, fmt.Errorf("duration %q must be zero or greater", pc.KillGrace)
	}
	return grace, nil
}

func (pc *ProgramConfig) GetInitialDelay() (time.Duration, error) {
	if pc.InitialDelay == "" {
		return 0, nil
	}
	return time.ParseDuration(pc.InitialDelay)
}

var sizeRegex = regexp.MustCompile(`^(?P<amount>\d+)(?P<unit>B|KB|MB|GB|TB)$`)

func (pc *ProgramConfig) GetBufferSizeLimit() (int, error) {
	if pc.BufferSizeLimit == "" {
		return 0, nil
	}

	match := sizeRegex.FindStringSubmatch(pc.BufferSizeLimit)
	if len(match) == 0 {
		return 0, fmt.Errorf(
			"invalid buffer size %q (expected <number><unit> with unit B, KB, MB, GB or TB)",
			pc.BufferSizeLimit,
		)
	}

	amount := match[1]
	unit := match[2]

	var multiplier int64
	switch unit {
	case "B":
		multiplier = 1
	case "KB":
		multiplier = 1024
	case "MB":
		multiplier = 1024 * 1024
	case "GB":
		multiplier = 1024 * 1024 * 1024
	case "TB":
		multiplier = 1024 * 1024 * 1024 * 1024
	}

	v64, err := strconv.ParseInt(amount, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid buffer size %q: %w", pc.BufferSizeLimit, err)
	}

	return int(v64 * multiplier), nil
}

func LoadConfig(filename string) (*Config, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	return Parse(data, filepath.Ext(filename))
}

// Parse decodes and validates a configuration. format is a file extension: .yaml, .yml or .json.
func Parse(data []byte, format string) (*Config, error) {
	var config Config
	ext := strings.ToLower(format)

	switch ext {
	case ".yaml", ".yml":
		if err := yaml.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("failed to parse YAML config: %w", err)
		}
	case ".json":
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("failed to parse JSON config: %w", err)
		}
	default:
		return nil, fmt.Errorf(
			"unsupported config file format: %s (supported: .yaml, .yml, .json)",
			ext,
		)
	}

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &config, nil
}

func (c *Config) Validate() error {
	if len(c.Programs) == 0 {
		return errors.New("no programs defined in config")
	}

	if _, err := c.Storage.Settings(); err != nil {
		return err
	}

	programNames := make(map[string]bool)
	for i, program := range c.Programs {
		if program.Name == "" {
			return fmt.Errorf("program at index %d missing name", i)
		}
		if program.Command == "" {
			return fmt.Errorf("program %s missing command", program.Name)
		}
		if programNames[program.Name] {
			return fmt.Errorf("duplicate program name: %s", program.Name)
		}

		if err := program.validateDurations(); err != nil {
			return err
		}

		if program.RetryCount < 0 {
			return fmt.Errorf(
				"invalid retry count for program %s: retry_count if set must be zero or greater",
				program.Name,
			)
		}

		if _, err := program.GetBufferSizeLimit(); err != nil {
			return fmt.Errorf("invalid buffer_size_limit for program %s: %w", program.Name, err)
		}

		programNames[program.Name] = true
	}

	return nil
}

func (pc *ProgramConfig) validateDurations() error {
	if _, err := pc.GetInterval(); err != nil {
		return fmt.Errorf("invalid interval for program %s: %w", pc.Name, err)
	}

	if _, err := pc.GetInitialDelay(); err != nil {
		return fmt.Errorf("invalid initial_delay for program %s: %w", pc.Name, err)
	}

	if _, err := pc.GetRetryDelay(); err != nil {
		return fmt.Errorf("invalid retry_delay for program %s: %w", pc.Name, err)
	}

	if _, err := pc.GetDeadline(); err != nil {
		return fmt.Errorf("invalid deadline for program %s: %w", pc.Name, err)
	}

	if _, err := pc.GetKillGrace(); err != nil {
		return fmt.Errorf("invalid kill_grace for program %s: %w", pc.Name, err)
	}

	return nil
}
