package audit

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"digitalartmuseum/archive/internal/model"
)

func TestLogger_LogAndRead(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "audit", "audit.jsonl")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	entries := []Entry{
		{Op: OpCopy, Source: "/src/a.jpg", Target: "/dst/a.jpg", Checksum: "c1"},
		{Op: OpException, Source: "/src/b.jpg", Status: "duplicate", Detail: "dup of /dst/a.jpg"},
	}
	for _, e := range entries {
		if err := logger.Log(e); err != nil {
			t.Fatalf("Log: %v", err)
		}
	}
	if err := logger.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("audit log is empty")
	}
	lines := 0
	for _, b := range data {
		if b == '\n' {
			lines++
		}
	}
	if lines != 2 {
		t.Fatalf("expected 2 log lines, got %d", lines)
	}
}

func TestGenerateReport(t *testing.T) {
	records := []model.ImageRecord{
		{Status: model.StatusArchived, SourcePath: "/a.jpg", FileName: "a.jpg"},
		{Status: model.StatusArchived, SourcePath: "/b.jpg", FileName: "b.jpg"},
		{Status: model.StatusDuplicate, SourcePath: "/c.jpg", FileName: "c.jpg", Reason: "dup"},
		{Status: model.StatusMissingMetadata, SourcePath: "/d.jpg", FileName: "d.jpg"},
		{Status: model.StatusInvalid, SourcePath: "/e.jpg", FileName: "e.jpg"},
		{Status: model.StatusSkipped, SourcePath: "/f.jpg", FileName: "f.jpg"},
	}
	now := time.Now()
	r := GenerateReport(records, now, now.Add(5*time.Second), false, "/in", "/out", 3)
	if r.Summary.Total != 6 {
		t.Fatalf("expected total 6, got %d", r.Summary.Total)
	}
	if r.Summary.Archived != 2 {
		t.Errorf("expected 2 archived, got %d", r.Summary.Archived)
	}
	if r.Summary.Duplicates != 1 {
		t.Errorf("expected 1 duplicate, got %d", r.Summary.Duplicates)
	}
	if r.Summary.Skipped != 1 {
		t.Errorf("expected 1 skipped, got %d", r.Summary.Skipped)
	}
	if len(r.Exceptions) != 3 {
		t.Errorf("expected 3 exception entries, got %d", len(r.Exceptions))
	}
}

func TestRollback(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "audit.jsonl")
	logger, _ := NewLogger(logPath)

	target1 := filepath.Join(dir, "archive", "A001_齐白石", "a.jpg")
	target2 := filepath.Join(dir, "archive", "A001_齐白石", "b.jpg")
	os.MkdirAll(filepath.Dir(target1), 0o755)
	os.WriteFile(target1, []byte("img1"), 0o644)
	os.WriteFile(target2, []byte("img2"), 0o644)

	logger.Log(Entry{Op: OpCopy, Source: "/src/a.jpg", Target: target1, Checksum: "c1"})
	logger.Log(Entry{Op: OpCopy, Source: "/src/b.jpg", Target: target2, Checksum: "c2"})
	logger.Close()

	result, err := Rollback(logPath)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if result.DeletedFiles != 2 {
		t.Fatalf("expected 2 deleted, got %d", result.DeletedFiles)
	}
	if _, err := os.Stat(target1); !os.IsNotExist(err) {
		t.Error("target1 should be deleted")
	}
	if _, err := os.Stat(target2); !os.IsNotExist(err) {
		t.Error("target2 should be deleted")
	}
}
