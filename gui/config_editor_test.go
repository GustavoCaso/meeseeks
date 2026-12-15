package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/GustavoCaso/meeseeks/internal/config"
)

const sampleConfig = `# managed by hand
programs:
  # serves the docs
  - name: "web"
    command: python
    args: ["-m", "http.server"]
  - name: health
    command: curl
    interval: 30s
`

func programNames(t *testing.T, data []byte) []string {
	t.Helper()
	cfg, err := config.Parse(data, ".yaml")
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, data)
	}
	names := make([]string, len(cfg.Programs))
	for i, program := range cfg.Programs {
		names[i] = program.Name
	}
	return names
}

func TestUpsertProgramAppendsAndKeepsComments(t *testing.T) {
	out, err := upsertProgram(
		[]byte(sampleConfig),
		"",
		config.ProgramConfig{Name: "worker", Command: "sleep", Args: []string{"60"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := programNames(t, out); !reflect.DeepEqual(got, []string{"web", "health", "worker"}) {
		t.Fatalf("names = %v", got)
	}
	for _, want := range []string{"# managed by hand", "# serves the docs", `args: ["-m", "http.server"]`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestUpsertProgramReplacesInPlace(t *testing.T) {
	out, err := upsertProgram(
		[]byte(sampleConfig),
		"web",
		config.ProgramConfig{Name: "site", Command: "python3", RetryCount: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := programNames(t, out); !reflect.DeepEqual(got, []string{"site", "health"}) {
		t.Fatalf("names = %v", got)
	}
	if !strings.Contains(string(out), "# serves the docs") ||
		!strings.Contains(string(out), "retry_count: 2") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestUpsertProgramUnknownOriginal(t *testing.T) {
	_, err := upsertProgram(
		[]byte(sampleConfig),
		"missing",
		config.ProgramConfig{Name: "x", Command: "y"},
	)
	if err == nil || err.Error() != `program "missing" is not in the configuration` {
		t.Fatalf("err = %v", err)
	}
}

func TestUpsertProgramIntoEmptyAndFlowDocuments(t *testing.T) {
	for _, input := range []string{"", "# only a comment\n", "programs: []\n", "programs:\n"} {
		out, err := upsertProgram([]byte(input), "", config.ProgramConfig{Name: "a", Command: "b"})
		if err != nil {
			t.Fatalf("input %q: %v", input, err)
		}
		if !strings.Contains(string(out), "programs:\n  - name: a\n    command: b\n") {
			t.Fatalf("input %q produced:\n%s", input, out)
		}
	}
}

func TestUpsertProgramRejectsNonMapping(t *testing.T) {
	if _, err := upsertProgram(
		[]byte("- a\n- b\n"),
		"",
		config.ProgramConfig{Name: "a", Command: "b"},
	); !errors.Is(
		err,
		errNotMapping,
	) {
		t.Fatalf("err = %v", err)
	}
	if _, err := upsertProgram(
		[]byte("programs: web\n"),
		"",
		config.ProgramConfig{Name: "a", Command: "b"},
	); !errors.Is(
		err,
		errProgramsNotList,
	) {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveProgram(t *testing.T) {
	out, err := removeProgram([]byte(sampleConfig), "health")
	if err != nil {
		t.Fatal(err)
	}
	if got := programNames(t, out); !reflect.DeepEqual(got, []string{"web"}) {
		t.Fatalf("names = %v", got)
	}
	if _, err = removeProgram([]byte(sampleConfig), "nope"); err == nil {
		t.Fatal("expected error for unknown program")
	}
}

func TestRevisionOf(t *testing.T) {
	if revisionOf([]byte("a")) == revisionOf([]byte("b")) || len(revisionOf(nil)) != 64 {
		t.Fatal("revisions must differ per content and be hex sha256")
	}
}

type fakeReload struct {
	calls int
	err   error
}

func (f *fakeReload) reload() error {
	f.calls++
	return f.err
}

func newTestEditor(t *testing.T, content string) (*ConfigEditor, *fakeReload, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reloads := &fakeReload{}
	return NewConfigEditor(path, reloads.reload), reloads, path
}

func mustLoad(t *testing.T, editor *ConfigEditor) ConfigDocument {
	t.Helper()
	doc, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfigEditorLoadMissingFile(t *testing.T) {
	editor, _, path := newTestEditor(t, "")
	doc := mustLoad(t, editor)
	if doc.Exists || doc.Raw != "" || doc.Revision != "" || doc.Programs == nil ||
		len(doc.Programs) != 0 ||
		doc.Error != "" ||
		doc.Path != path {
		t.Fatalf("doc = %+v", doc)
	}
}

func TestConfigEditorLoadReportsInvalidFile(t *testing.T) {
	editor, _, _ := newTestEditor(t, "programs:\n  - name: web\n")
	doc := mustLoad(t, editor)
	if !doc.Exists || !strings.Contains(doc.Error, "program web missing command") ||
		len(doc.Programs) != 0 {
		t.Fatalf("doc = %+v", doc)
	}
}

func TestConfigEditorLoadParsesPrograms(t *testing.T) {
	editor, _, _ := newTestEditor(t, sampleConfig)
	doc := mustLoad(t, editor)
	if len(doc.Programs) != 2 || doc.Programs[1].Interval != "30s" ||
		doc.Revision != revisionOf([]byte(sampleConfig)) {
		t.Fatalf("doc = %+v", doc)
	}
}

func TestConfigEditorSaveRawRejectsInvalidConfig(t *testing.T) {
	editor, reloads, path := newTestEditor(t, sampleConfig)
	doc := mustLoad(t, editor)
	_, err := editor.SaveRaw("programs: []\n", doc.Revision)
	if err == nil || !strings.Contains(err.Error(), "no programs defined in config") {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, path) != sampleConfig || reloads.calls != 0 {
		t.Fatal("invalid config was written or reloaded")
	}
}

func TestConfigEditorSaveRawWritesAndReloads(t *testing.T) {
	editor, reloads, path := newTestEditor(t, sampleConfig)
	doc := mustLoad(t, editor)
	raw := sampleConfig + "  - name: extra\n    command: echo\n"
	result, err := editor.SaveRaw(raw, doc.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, path) != raw || !result.Reloaded || result.Warning != "" || reloads.calls != 1 ||
		result.Document.Revision != revisionOf([]byte(raw)) || len(result.Document.Programs) != 3 {
		t.Fatalf("result = %+v reloads=%d", result, reloads.calls)
	}
}

func TestConfigEditorSaveDetectsChangedFile(t *testing.T) {
	editor, reloads, path := newTestEditor(t, sampleConfig)
	doc := mustLoad(t, editor)
	other := "programs:\n  - name: other\n    command: echo\n"
	if err := os.WriteFile(path, []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := editor.SaveProgram("", config.ProgramConfig{Name: "x", Command: "y"}, doc.Revision)
	if !errors.Is(err, errConfigChanged) || readFile(t, path) != other || reloads.calls != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigEditorSaveReportsReloadFailure(t *testing.T) {
	editor, reloads, path := newTestEditor(t, sampleConfig)
	reloads.err = errors.New("meeseeks server not running (socket not found)")
	doc := mustLoad(t, editor)
	result, err := editor.DeleteProgram("health", doc.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if result.Reloaded ||
		result.Warning != "Saved, but the daemon was not reloaded: meeseeks server not running (socket not found)" {
		t.Fatalf("result = %+v", result)
	}
	if got := programNames(t, []byte(readFile(t, path))); !reflect.DeepEqual(got, []string{"web"}) {
		t.Fatalf("names = %v", got)
	}
}

func TestConfigEditorSaveProgramRejectsDuplicateName(t *testing.T) {
	editor, _, path := newTestEditor(t, sampleConfig)
	doc := mustLoad(t, editor)
	_, err := editor.SaveProgram(
		"",
		config.ProgramConfig{Name: "health", Command: "x"},
		doc.Revision,
	)
	if err == nil || !strings.Contains(err.Error(), "duplicate program name: health") ||
		readFile(t, path) != sampleConfig {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigEditorDeleteLastProgramFails(t *testing.T) {
	editor, _, _ := newTestEditor(t, "programs:\n  - name: only\n    command: echo\n")
	doc := mustLoad(t, editor)
	if _, err := editor.DeleteProgram("only", doc.Revision); err == nil ||
		!strings.Contains(err.Error(), "no programs defined in config") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigEditorCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.yaml")
	editor := NewConfigEditor(path, (&fakeReload{}).reload)
	if _, err := editor.SaveProgram(
		"",
		config.ProgramConfig{Name: "first", Command: "echo"},
		"",
	); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v", info, err)
	}
}

func TestConfigEditorKeepsFileModeAndSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dotfiles", "config.yaml")
	link := filepath.Join(root, "meeseeks", "config.yaml")
	for _, dir := range []string{filepath.Dir(target), filepath.Dir(link)} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(target, []byte(sampleConfig), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	editor := NewConfigEditor(link, (&fakeReload{}).reload)
	doc := mustLoad(t, editor)
	if _, err := editor.DeleteProgram("health", doc.Revision); err != nil {
		t.Fatal(err)
	}
	linkInfo, err := os.Lstat(link)
	if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: %v %v", linkInfo, err)
	}
	targetInfo, err := os.Stat(target)
	if err != nil || targetInfo.Mode().Perm() != 0o640 {
		t.Fatalf("target mode: %v %v", targetInfo, err)
	}
	if got := programNames(
		t,
		[]byte(readFile(t, target)),
	); !reflect.DeepEqual(
		got,
		[]string{"web"},
	) {
		t.Fatalf("names = %v", got)
	}
}

func TestConfigEditorSaveReturnsSavedDocumentWhenFileBecomesUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	// The reload makes the file unreadable; the result must still describe the save.
	editor := NewConfigEditor(path, func() error {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		return errors.New("daemon offline")
	})
	result, err := editor.SaveProgram("", config.ProgramConfig{Name: "first", Command: "echo"}, "")
	if err != nil {
		t.Fatalf("SaveProgram() error = %v, want nil because the file was written", err)
	}
	if result.Reloaded || !strings.Contains(result.Warning, "daemon offline") {
		t.Fatalf("result = %+v", result)
	}
	doc := result.Document
	if !doc.Exists || doc.Path != path || doc.Raw == "" ||
		doc.Revision != revisionOf([]byte(doc.Raw)) ||
		len(doc.Programs) != 1 || doc.Programs[0].Name != "first" {
		t.Fatalf("document = %+v", doc)
	}
}

func TestConfigEditorSaveLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(sampleConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	editor := NewConfigEditor(path, (&fakeReload{}).reload)
	doc := mustLoad(t, editor)
	if _, err := editor.DeleteProgram("health", doc.Revision); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.yaml" {
		t.Fatalf("entries = %v, want only config.yaml", entries)
	}
}
