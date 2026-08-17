package pipeline

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"digitalartmuseum/archive/internal/config"
)

func makeImg(t *testing.T, path string, w, h int) {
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
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (cfg *config.Config, cleanup func()) {
	t.Helper()
	inputDir := t.TempDir()
	outputDir := t.TempDir()
	manifestDir := t.TempDir()

	makeImg(t, filepath.Join(inputDir, "齐白石_水墨_001.jpg"), 800, 600)
	makeImg(t, filepath.Join(inputDir, "徐悲鸿_骏马_002.jpg"), 1200, 900)
	makeImg(t, filepath.Join(inputDir, "未知作者_作品.jpg"), 800, 600)

	// 重复件：与第一张内容完全相同。
	data, _ := os.ReadFile(filepath.Join(inputDir, "齐白石_水墨_001.jpg"))
	os.WriteFile(filepath.Join(inputDir, "齐白石_水墨_copy.jpg"), data, 0o644)

	manifestPath := filepath.Join(manifestDir, "artists.csv")
	os.WriteFile(manifestPath, []byte(
		"artist_id,name,category,region\nA001,齐白石,参展艺术家,北京\nA002,徐悲鸿,参展艺术家,北京\n"),
		0o644)

	cfg = &config.Config{
		InputDir:     inputDir,
		ManifestFile: manifestPath,
		OutputDir:    outputDir,
		Workers:      2,
		Extensions:   []string{".jpg", ".jpeg", ".png"},
	}
	cfg.Validate()
	return cfg, func() {}
}

func TestPipeline_FullRun(t *testing.T) {
	cfg, _ := setup(t)
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	report, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Summary.Total != 4 {
		t.Fatalf("expected 4 total, got %d", report.Summary.Total)
	}
	if report.Summary.Archived != 2 {
		t.Errorf("expected 2 archived, got %d", report.Summary.Archived)
	}
	if report.Summary.Duplicates != 1 {
		t.Errorf("expected 1 duplicate, got %d", report.Summary.Duplicates)
	}
	if report.Summary.MissingMetadata != 1 {
		t.Errorf("expected 1 missing metadata, got %d", report.Summary.MissingMetadata)
	}

	entries := walkArchive(t, filepath.Join(cfg.OutputDir, "archive"))
	if len(entries) != 2 {
		t.Errorf("expected 2 files in archive, got %d", len(entries))
	}
}

func TestPipeline_DryRun(t *testing.T) {
	cfg, _ := setup(t)
	cfg.DryRun = true
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	report, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Mode != "dry-run" {
		t.Errorf("expected dry-run mode, got %s", report.Mode)
	}
	archiveDir := filepath.Join(cfg.OutputDir, "archive")
	if _, err := os.Stat(archiveDir); !os.IsNotExist(err) {
		t.Error("dry-run should not create archive directory")
	}
	if _, err := os.Stat(filepath.Join(cfg.OutputDir, "impact.json")); err != nil {
		t.Error("dry-run should produce impact.json")
	}
}

func TestPipeline_Idempotent(t *testing.T) {
	cfg, _ := setup(t)

	p1, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	r1, err := p1.Run(context.Background())
	if err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	firstEntries := walkArchive(t, filepath.Join(cfg.OutputDir, "archive"))

	// 第二次运行——全部跳过，不重复归档。
	p2, err := New(cfg)
	if err != nil {
		t.Fatalf("New 2: %v", err)
	}
	r2, err := p2.Run(context.Background())
	if err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	if r2.Summary.Archived != 0 {
		t.Errorf("second run should not re-archive, got %d", r2.Summary.Archived)
	}
	if r2.Summary.Skipped != r1.Summary.Total {
		t.Errorf("second run should skip all %d files, got %d skipped",
			r1.Summary.Total, r2.Summary.Skipped)
	}
	// 归档目录文件数不变。
	secondEntries := walkArchive(t, filepath.Join(cfg.OutputDir, "archive"))
	if len(firstEntries) != len(secondEntries) {
		t.Errorf("archive file count changed: %d -> %d",
			len(firstEntries), len(secondEntries))
	}
}

func walkArchive(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk archive: %v", err)
	}
	return files
}
