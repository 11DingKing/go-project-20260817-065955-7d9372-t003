package archive

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"digitalartmuseum/archive/internal/audit"
	"digitalartmuseum/archive/internal/manifest"
	"digitalartmuseum/archive/internal/model"
)

// Config 控制归档器行为。
type Config struct {
	OutputDir string
	Manifest  *manifest.Manifest
	DryRun    bool
	LinkMode  bool
}

// Archiver 将扫描后的影像记录按规范归档，处理归属匹配、去重与冲突检测。
// 非并发安全，由 pipeline 串行调用。
type Archiver struct {
	cfg       Config
	audit     *audit.Logger
	checksums map[string]string // checksum -> target path（已归档）
	paths     map[string]string // target path -> checksum（命名冲突检测）
}

// New 创建归档器实例。
func New(cfg Config, logger *audit.Logger) *Archiver {
	return &Archiver{
		cfg:       cfg,
		audit:     logger,
		checksums: make(map[string]string),
		paths:     make(map[string]string),
	}
}

// Process 处理单条影像记录，设置其最终状态并写入审计日志。
// 所有可预期的异常（重复、冲突、缺失元数据等）在内部处理并返回 nil；
// 仅在出现非预期错误时返回 error。
func (a *Archiver) Process(rec *model.ImageRecord) error {
	// 扫描阶段已标记的无效件直接隔离。
	if rec.Status == model.StatusInvalid || rec.Status == model.StatusError {
		return a.exception(rec, rec.Status, rec.Reason)
	}

	// 归属匹配：先查文件名，再查完整路径。
	artist, ok := a.cfg.Manifest.MatchByFilename(rec.FileName)
	if !ok {
		artist, ok = a.cfg.Manifest.MatchByPath(rec.RelPath)
	}
	if !ok {
		return a.exception(rec, model.StatusMissingMetadata, "no matching artist in manifest")
	}
	rec.ArtistID = artist.ID
	rec.ArtistName = artist.Name
	rec.Category = artist.Category

	// 重复件检测：同一校验和只归档首次出现。
	if existing, dup := a.checksums[rec.Checksum]; dup {
		return a.exception(rec, model.StatusDuplicate,
			fmt.Sprintf("duplicate of %s", existing))
	}

	target := a.buildTargetPath(rec)
	rec.TargetPath = target

	// 命名冲突检测：不同校验和落到同一目标路径。
	if existingCS, conflict := a.paths[target]; conflict && existingCS != rec.Checksum {
		return a.exception(rec, model.StatusConflict,
			fmt.Sprintf("target path collides with checksum %s", existingCS))
	}

	if a.cfg.DryRun {
		rec.Status = model.StatusArchived
		rec.ProcessedAt = time.Now()
		a.checksums[rec.Checksum] = target
		a.paths[target] = rec.Checksum
		_ = a.audit.Log(audit.Entry{
			Op:       audit.OpPlan,
			Source:   rec.SourcePath,
			Target:   target,
			Checksum: rec.Checksum,
			Status:   string(rec.Status),
			Detail:   "dry-run: planned archive",
		})
		return nil
	}

	// 幂等保护：目标已存在则跳过，避免覆盖。
	if _, err := os.Stat(target); err == nil {
		rec.Status = model.StatusSkipped
		rec.ProcessedAt = time.Now()
		a.checksums[rec.Checksum] = target
		a.paths[target] = rec.Checksum
		_ = a.audit.Log(audit.Entry{
			Op:       audit.OpSkip,
			Source:   rec.SourcePath,
			Target:   target,
			Checksum: rec.Checksum,
			Detail:   "target already exists",
		})
		return nil
	}

	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return a.exception(rec, model.StatusError, fmt.Sprintf("mkdir: %v", err))
	}

	op := audit.OpCopy
	if a.cfg.LinkMode {
		if err := os.Link(rec.SourcePath, target); err != nil {
			// 跨文件系统等场景回退到复制。
			if err := a.copyFile(rec.SourcePath, target); err != nil {
				return a.exception(rec, model.StatusError, fmt.Sprintf("link/copy: %v", err))
			}
		} else {
			op = audit.OpLink
		}
	} else {
		if err := a.copyFile(rec.SourcePath, target); err != nil {
			return a.exception(rec, model.StatusError, fmt.Sprintf("copy: %v", err))
		}
	}

	rec.Status = model.StatusArchived
	rec.ProcessedAt = time.Now()
	a.checksums[rec.Checksum] = target
	a.paths[target] = rec.Checksum
	if err := a.audit.Log(audit.Entry{
		Op:       op,
		Source:   rec.SourcePath,
		Target:   target,
		Checksum: rec.Checksum,
		Status:   string(rec.Status),
	}); err != nil {
		return fmt.Errorf("audit log: %w", err)
	}
	return nil
}

// buildTargetPath 生成规范化的归档目标路径。
func (a *Archiver) buildTargetPath(rec *model.ImageRecord) string {
	category := string(rec.Category)
	if category == "" {
		category = string(model.CategoryUnknown)
	}
	artistDir := fmt.Sprintf("%s_%s", rec.ArtistID, sanitize(rec.ArtistName))
	return filepath.Join(a.cfg.OutputDir, "archive", category, artistDir, rec.FileName)
}

// copyFile 使用「临时文件 + 原子重命名」确保写操作的原子性。
func (a *Archiver) copyFile(src, dst string) error {
	srcF, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcF.Close()

	tmp := dst + ".tmp"
	dstF, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dstF, srcF); err != nil {
		dstF.Close()
		os.Remove(tmp)
		return err
	}
	if err := dstF.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (a *Archiver) exception(rec *model.ImageRecord, status model.RecordStatus, reason string) error {
	rec.Status = status
	rec.Reason = reason
	_ = a.audit.Log(audit.Entry{
		Op:       audit.OpException,
		Source:   rec.SourcePath,
		Target:   rec.TargetPath,
		Checksum: rec.Checksum,
		Status:   string(status),
		Detail:   reason,
	})
	return nil
}

// sanitize 移除文件系统不允许的字符。
func sanitize(name string) string {
	r := strings.NewReplacer(
		"/", "_", "\\", "_", ":", "_", "*", "_",
		"?", "_", "\"", "_", "<", "_", ">", "_", "|", "_",
	)
	return strings.TrimSpace(r.Replace(name))
}
