package scan

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"digitalartmuseum/archive/internal/model"
)

func createTestImage(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	switch filepath.Ext(path) {
	case ".png":
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode png: %v", err)
		}
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatalf("encode jpeg: %v", err)
		}
	}
}

func TestScan_ValidImages(t *testing.T) {
	dir := t.TempDir()
	createTestImage(t, filepath.Join(dir, "work1.png"), 800, 600)
	createTestImage(t, filepath.Join(dir, "work2.jpg"), 1200, 900)

	s := New(Config{RootDir: dir, Workers: 2})
	records, err := s.Scan(context.Background())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	for _, rec := range records {
		if rec.Status != model.StatusPending {
			t.Errorf("expected pending, got %s for %s", rec.Status, rec.FileName)
		}
		if rec.Checksum == "" {
			t.Errorf("empty checksum for %s", rec.FileName)
		}
		if rec.Width == 0 || rec.Height == 0 {
			t.Errorf("zero dimensions for %s", rec.FileName)
		}
	}
}

func TestScan_InvalidFormat(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "not_an_image.jpg")
	if err := os.WriteFile(bad, []byte("this is plain text"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(Config{RootDir: dir, Workers: 1})
	records, err := s.Scan(context.Background())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Status != model.StatusInvalid {
		t.Errorf("expected invalid status, got %s", records[0].Status)
	}
	if records[0].Checksum == "" {
		t.Error("checksum should still be computed for invalid files")
	}
}

func TestScan_MinResolution(t *testing.T) {
	dir := t.TempDir()
	createTestImage(t, filepath.Join(dir, "small.png"), 100, 100)
	createTestImage(t, filepath.Join(dir, "big.png"), 2000, 1500)

	s := New(Config{RootDir: dir, Workers: 2, MinWidth: 1024, MinHeight: 768})
	records, err := s.Scan(context.Background())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	invalid := 0
	pending := 0
	for _, rec := range records {
		if rec.Status == model.StatusInvalid {
			invalid++
		}
		if rec.Status == model.StatusPending {
			pending++
		}
	}
	if invalid != 1 {
		t.Errorf("expected 1 invalid (low res), got %d", invalid)
	}
	if pending != 1 {
		t.Errorf("expected 1 pending, got %d", pending)
	}
}

func TestScan_CancelledContext(t *testing.T) {
	dir := t.TempDir()
	createTestImage(t, filepath.Join(dir, "work.png"), 100, 100)

	s := New(Config{RootDir: dir, Workers: 2})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.Scan(ctx)
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
}
