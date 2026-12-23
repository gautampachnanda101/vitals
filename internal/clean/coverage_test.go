package clean

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestHistoryReadsRecordsFromIsolatedConfigDir(t *testing.T) {
	isolateConfigDir(t)
	if got := History(); len(got) != 0 {
		t.Fatalf("fresh config dir should have no history, got %d", len(got))
	}

	path, ok := cleanHistoryPath()
	if !ok {
		t.Skip("no user config dir on this platform")
	}
	if err := appendCleanHistoryTo(path, RunRecord{}); err != nil {
		t.Fatal(err)
	}
	if got := History(); len(got) != 1 {
		t.Fatalf("History() = %d records, want 1", len(got))
	}
}

func TestAppendCleanHistoryToReportsUnwritablePath(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A regular file where a directory is needed: MkdirAll must fail.
	if err := appendCleanHistoryTo(filepath.Join(blocker, "sub", "h.jsonl"), RunRecord{}); err == nil {
		t.Fatal("expected an error when the parent is a regular file")
	}
	// A directory where the history file belongs: Create must fail.
	if err := appendCleanHistoryTo(dir, RunRecord{}); err == nil {
		t.Fatal("expected an error when the history path is a directory")
	}
}

func TestFreeSpaceReportsPositiveBytesForRoot(t *testing.T) {
	if got := freeSpace(); got <= 0 {
		t.Fatalf("freeSpace() = %d, want > 0 on a real filesystem", got)
	}
}

func TestReclaimableSummaryIsSortedAndPositive(t *testing.T) {
	// Resolve symlinks (macOS /tmp -> /private/tmp): the plan deliberately
	// refuses any target that has a symlink ancestor.
	home := planTree(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", home)
	// The default selection also scans the OS temp dir; give it an empty one
	// so files from other tests cannot make the preview incomplete.
	empty := t.TempDir()
	t.Setenv("TMPDIR", empty)
	t.Setenv("TEMP", empty)
	t.Setenv("TMP", empty)
	cache := filepath.Join(home, ".cache", "pip")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	for name, size := range map[string]int{"small": 10, "big": 5000} {
		f := filepath.Join(cache, name)
		if err := os.WriteFile(f, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}

	// Completeness is not asserted: the default selection also scans real
	// system directories (e.g. /var/tmp), which vary by host and CI image.
	entries, _ := ReclaimableSummary(10 * time.Second)
	if !sort.SliceIsSorted(entries, func(i, j int) bool { return entries[i].Bytes > entries[j].Bytes }) {
		t.Fatalf("entries not sorted largest first: %+v", entries)
	}
	for _, e := range entries {
		if e.Bytes <= 0 {
			t.Fatalf("zero-byte entry leaked into summary: %+v", e)
		}
	}
}

func TestAppendCleanHistoryRefusesToTruncateOnOversizedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clean_history.jsonl")
	if err := appendCleanHistoryTo(path, RunRecord{}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// One line larger than the scanner's 1 MiB limit.
	if _, err := f.WriteString(strings.Repeat("x", 2<<20) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	before, _ := os.ReadFile(path)

	if err := appendCleanHistoryTo(path, RunRecord{}); err == nil {
		t.Fatal("expected an error instead of rewriting from a partial read")
	}
	after, _ := os.ReadFile(path)
	if len(after) != len(before) {
		t.Fatalf("history file was modified: %d -> %d bytes", len(before), len(after))
	}
}
