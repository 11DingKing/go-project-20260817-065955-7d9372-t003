package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckpoint_SaveLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "checkpoint.json")
	cp := New(path)
	cp.MarkProcessed("/images/a.jpg", FileState{
		Checksum:   "deadbeef",
		Status:     "archived",
		TargetPath: filepath.Join(dir, "archive", "a.jpg"),
	})
	if err := cp.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Count() != 1 {
		t.Fatalf("expected 1 file, got %d", loaded.Count())
	}
	fs := loaded.Files["/images/a.jpg"]
	if fs.Checksum != "deadbeef" || fs.Status != "archived" {
		t.Fatalf("unexpected file state: %+v", fs)
	}
}

func TestCheckpoint_IsProcessed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "archive", "a.jpg")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("x"), 0o644)

	cp := New(filepath.Join(dir, "cp.json"))
	cp.MarkProcessed("/images/a.jpg", FileState{
		Checksum:   "c1",
		Status:     "archived",
		TargetPath: target,
	})

	if !cp.IsProcessed("/images/a.jpg", "c1") {
		t.Error("expected IsProcessed=true for matching checksum + existing target")
	}
	if cp.IsProcessed("/images/a.jpg", "different") {
		t.Error("expected false for non-matching checksum")
	}
	if cp.IsProcessed("/images/other.jpg", "c1") {
		t.Error("expected false for unknown path")
	}

	// 删除目标文件后应判定为未完成。
	os.Remove(target)
	if cp.IsProcessed("/images/a.jpg", "c1") {
		t.Error("expected false when target is missing")
	}
}

func TestCheckpoint_Resume(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cp.json")
	cp1 := New(path)
	cp1.MarkProcessed("/a.jpg", FileState{Checksum: "c1", Status: "archived", TargetPath: "/out/a.jpg"})
	cp1.Save()

	// 模拟中断后重新加载。
	cp2, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cp2.Status("/a.jpg") != "archived" {
		t.Fatalf("expected archived status after reload, got %s", cp2.Status("/a.jpg"))
	}
	// 新文件不在检查点中，应返回空状态。
	if cp2.Status("/b.jpg") != "" {
		t.Fatalf("expected empty status for unprocessed file")
	}
}
