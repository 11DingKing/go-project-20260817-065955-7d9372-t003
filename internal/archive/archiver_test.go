package archive

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"digitalartmuseum/archive/internal/audit"
	"digitalartmuseum/archive/internal/manifest"
	"digitalartmuseum/archive/internal/model"
)

func makeImage(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 0, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
}

func newTestArchiver(t *testing.T) (*Archiver, *manifest.Manifest, string, *audit.Logger) {
	t.Helper()
	outputDir := t.TempDir()
	logDir := filepath.Join(outputDir, "audit")
	logger, err := audit.NewLogger(filepath.Join(logDir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	csvData := "artist_id,name,category,region\nA001,齐白石,参展艺术家,北京\nM001,林风眠,会员,广东\n"
	m, _ := manifest.LoadFromReader(strings.NewReader(csvData))
	ar := New(Config{OutputDir: outputDir, Manifest: m}, logger)
	return ar, m, outputDir, logger
}

func TestArchiver_ArchiveFile(t *testing.T) {
	ar, _, outputDir, logger := newTestArchiver(t)
	defer logger.Close()

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "齐白石_水墨_001.jpg")
	makeImage(t, src, 800, 600)
	data, _ := os.ReadFile(src)

	rec := &model.ImageRecord{
		SourcePath: src,
		FileName:   "齐白石_水墨_001.jpg",
		RelPath:    "齐白石_水墨_001.jpg",
		Status:     model.StatusPending,
		Checksum:   "abc123",
		FileSize:   int64(len(data)),
	}
	if err := ar.Process(rec); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if rec.Status != model.StatusArchived {
		t.Fatalf("expected archived, got %s", rec.Status)
	}
	if _, err := os.Stat(rec.TargetPath); err != nil {
		t.Fatalf("target not created: %v", err)
	}
	if !strings.HasPrefix(rec.TargetPath, filepath.Join(outputDir, "archive")) {
		t.Fatalf("unexpected target path: %s", rec.TargetPath)
	}
}

func TestArchiver_DuplicateDetection(t *testing.T) {
	ar, _, _, logger := newTestArchiver(t)
	defer logger.Close()

	srcDir := t.TempDir()
	src1 := filepath.Join(srcDir, "齐白石_水墨_001.jpg")
	src2 := filepath.Join(srcDir, "齐白石_水墨_001_copy.jpg")
	makeImage(t, src1, 800, 600)
	data, _ := os.ReadFile(src1)
	os.WriteFile(src2, data, 0o644)

	rec1 := &model.ImageRecord{SourcePath: src1, FileName: "齐白石_水墨_001.jpg", RelPath: "齐白石_水墨_001.jpg", Status: model.StatusPending, Checksum: "same"}
	rec2 := &model.ImageRecord{SourcePath: src2, FileName: "齐白石_水墨_001_copy.jpg", RelPath: "齐白石_水墨_001_copy.jpg", Status: model.StatusPending, Checksum: "same"}

	ar.Process(rec1)
	if err := ar.Process(rec2); err != nil {
		t.Fatalf("Process rec2: %v", err)
	}
	if rec2.Status != model.StatusDuplicate {
		t.Fatalf("expected duplicate, got %s", rec2.Status)
	}
}

func TestArchiver_MissingMetadata(t *testing.T) {
	ar, _, _, logger := newTestArchiver(t)
	defer logger.Close()

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "mystery.jpg")
	makeImage(t, src, 800, 600)

	rec := &model.ImageRecord{
		SourcePath: src, FileName: "mystery.jpg", RelPath: "mystery.jpg",
		Status: model.StatusPending, Checksum: "xyz",
	}
	if err := ar.Process(rec); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if rec.Status != model.StatusMissingMetadata {
		t.Fatalf("expected missing_metadata, got %s", rec.Status)
	}
}

func TestArchiver_DryRun(t *testing.T) {
	ar, _, outputDir, logger := newTestArchiver(t)
	ar.cfg.DryRun = true
	defer logger.Close()

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "齐白石_水墨_001.jpg")
	makeImage(t, src, 800, 600)

	rec := &model.ImageRecord{
		SourcePath: src, FileName: "齐白石_水墨_001.jpg", RelPath: "齐白石_水墨_001.jpg",
		Status: model.StatusPending, Checksum: "dry1",
	}
	if err := ar.Process(rec); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if rec.Status != model.StatusArchived {
		t.Fatalf("expected archived (planned), got %s", rec.Status)
	}
	// 预演模式不应写入实际文件。
	archiveDir := filepath.Join(outputDir, "archive")
	if entries, err := os.ReadDir(archiveDir); err == nil && len(entries) > 0 {
		t.Fatalf("dry-run should not create archive directory, found %d entries", len(entries))
	}
}
