package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/GustavoCaso/meeseeks/internal/config"
)

const (
	configFileMode = 0o600
	configDirMode  = 0o750
)

var errConfigChanged = errors.New(
	"the configuration changed on disk since it was opened; reload it and try again",
)

// ConfigDocument is the config file as the editor shows it.
type ConfigDocument struct {
	Path     string                 `json:"path"`
	Exists   bool                   `json:"exists"`
	Raw      string                 `json:"raw"`
	Revision string                 `json:"revision"` // "" when the file does not exist
	Programs []config.ProgramConfig `json:"programs"` // never nil; empty when Error is set
	Error    string                 `json:"error"`    // why the file on disk does not parse or validate
}

// SaveResult is the outcome of a save.
type SaveResult struct {
	Document ConfigDocument `json:"document"`
	Reloaded bool           `json:"reloaded"`
	Warning  string         `json:"warning"` // set when the file was saved but the daemon was not reloaded
}

// ConfigEditor edits the config file and applies saved changes to the daemon.
type ConfigEditor struct {
	path   string
	reload func() error // Service.Reload in the app
	mu     sync.Mutex
}

// NewConfigEditor edits the config file at path and calls reload after every save.
func NewConfigEditor(path string, reload func() error) *ConfigEditor {
	return &ConfigEditor{path: path, reload: reload}
}

// Load reads the config file. A missing file is not an error.
func (e *ConfigEditor) Load() (ConfigDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.load()
}

// SaveRaw replaces the whole config file with raw.
func (e *ConfigEditor) SaveRaw(raw, revision string) (SaveResult, error) {
	return e.update(revision, func([]byte) ([]byte, error) { return []byte(raw), nil })
}

// SaveProgram adds a program, or replaces the program called originalName.
func (e *ConfigEditor) SaveProgram(
	originalName string,
	program config.ProgramConfig,
	revision string,
) (SaveResult, error) {
	return e.update(revision, func(current []byte) ([]byte, error) {
		return upsertProgram(current, originalName, program)
	})
}

// DeleteProgram removes the program called name.
func (e *ConfigEditor) DeleteProgram(name, revision string) (SaveResult, error) {
	return e.update(revision, func(current []byte) ([]byte, error) {
		return removeProgram(current, name)
	})
}

func (e *ConfigEditor) load() (ConfigDocument, error) {
	data, err := os.ReadFile(e.path)
	if errors.Is(err, fs.ErrNotExist) {
		return ConfigDocument{Path: e.path, Programs: []config.ProgramConfig{}}, nil
	}
	if err != nil {
		return ConfigDocument{}, fmt.Errorf("failed to read %s: %w", e.path, err)
	}

	return e.document(data), nil
}

// document describes the existing config file whose contents are data.
func (e *ConfigEditor) document(data []byte) ConfigDocument {
	doc := ConfigDocument{
		Path:     e.path,
		Exists:   true,
		Raw:      string(data),
		Revision: revisionOf(data),
		Programs: []config.ProgramConfig{},
	}
	if cfg, parseErr := config.Parse(data, filepath.Ext(e.path)); parseErr != nil {
		doc.Error = parseErr.Error()
	} else {
		doc.Programs = cfg.Programs
	}
	return doc
}

func (e *ConfigEditor) update(
	revision string,
	change func(current []byte) ([]byte, error),
) (SaveResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	current, err := os.ReadFile(e.path)
	currentRevision := ""
	switch {
	case errors.Is(err, fs.ErrNotExist):
		current = nil
	case err != nil:
		return SaveResult{}, fmt.Errorf("failed to read %s: %w", e.path, err)
	default:
		currentRevision = revisionOf(current)
	}
	if currentRevision != revision {
		return SaveResult{}, errConfigChanged
	}

	updated, err := change(current)
	if err != nil {
		return SaveResult{}, err
	}
	cfg, err := config.Parse(updated, filepath.Ext(e.path))
	if err != nil {
		return SaveResult{}, err
	}

	if err = writeFileAtomic(e.path, updated); err != nil {
		return SaveResult{}, fmt.Errorf("failed to write %s: %w", e.path, err)
	}

	// The document is built from the bytes just written rather than re-read, so the
	// editor keeps the saved contents and revision even if the file becomes unreadable.
	result := SaveResult{
		Document: ConfigDocument{
			Path:     e.path,
			Exists:   true,
			Raw:      string(updated),
			Revision: revisionOf(updated),
			Programs: cfg.Programs,
		},
		Reloaded: true,
	}
	if err = e.reload(); err != nil {
		result.Reloaded = false
		result.Warning = "Saved, but the daemon was not reloaded: " + err.Error()
	}
	return result, nil
}

// writeFileAtomic replaces the file at path with data, so readers and a failed write
// never see a partial file. A symlinked path keeps its link: the file it points to is
// replaced. An existing file keeps its mode; a new one gets configFileMode.
func writeFileAtomic(path string, data []byte) error {
	target := path
	mode := os.FileMode(configFileMode)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
		info, statErr := os.Stat(target)
		if statErr != nil {
			return statErr
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, configDirMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		// After a successful rename the temporary name is gone and this is a no-op.
		_ = os.Remove(tmpName)
	}()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}
