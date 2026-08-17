package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"digitalartmuseum/archive/internal/model"
)

// Config 控制扫描器的行为。
type Config struct {
	RootDir    string
	Extensions []string
	MinWidth   int
	MinHeight  int
	Workers    int
}

// Scanner 遍历影像目录，对每件作品做完整性校验与格式/分辨率筛查。
type Scanner struct {
	cfg Config
}

// New 创建扫描器实例。
func New(cfg Config) *Scanner {
	if cfg.Workers <= 0 {
		cfg.Workers = 4
	}
	if len(cfg.Extensions) == 0 {
		cfg.Extensions = []string{".jpg", ".jpeg", ".png", ".gif"}
	}
	return &Scanner{cfg: cfg}
}

// Scan 遍历目录并并发处理每个影像文件，返回完整记录切片。
// 传入的 ctx 取消时，扫描立即终止并返回 context 错误。
func (s *Scanner) Scan(ctx context.Context) ([]model.ImageRecord, error) {
	paths, err := s.collectPaths(ctx)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, nil
	}

	records := make([]model.ImageRecord, len(paths))

	type result struct {
		index  int
		record model.ImageRecord
	}
	jobs := make(chan int, len(paths))
	results := make(chan result, len(paths))

	var wg sync.WaitGroup
	for w := 0; w < s.cfg.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				rec, err := s.scanFile(paths[idx])
				if err != nil {
					rec = model.ImageRecord{
						SourcePath: paths[idx],
						FileName:   filepath.Base(paths[idx]),
						Status:     model.StatusError,
						Reason:     err.Error(),
					}
				}
				select {
				case results <- result{index: idx, record: rec}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	for i := range paths {
		jobs <- i
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		records[r.index] = r.record
	}

	if ctx.Err() != nil {
		return records, ctx.Err()
	}
	return records, nil
}

func (s *Scanner) collectPaths(ctx context.Context) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(s.cfg.RootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		if s.hasValidExt(path) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", s.cfg.RootDir, err)
	}
	return paths, nil
}

func (s *Scanner) hasValidExt(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, e := range s.cfg.Extensions {
		if ext == strings.ToLower(e) {
			return true
		}
	}
	return false
}

// scanFile 对单个文件执行 SHA-256 完整性校验和格式/分辨率检测。
func (s *Scanner) scanFile(path string) (model.ImageRecord, error) {
	rec := model.ImageRecord{
		SourcePath: path,
		FileName:   filepath.Base(path),
		Status:     model.StatusPending,
	}

	if rel, err := filepath.Rel(s.cfg.RootDir, path); err == nil {
		rec.RelPath = rel
	}

	info, err := os.Stat(path)
	if err != nil {
		return rec, fmt.Errorf("stat: %w", err)
	}
	rec.FileSize = info.Size()
	rec.ModTime = info.ModTime()

	f, err := os.Open(path)
	if err != nil {
		return rec, fmt.Errorf("open: %w", err)
	}
	defer f.Close()

	// 第一阶段：读取整个文件计算 SHA-256，同时验证文件可完整读取。
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return rec, fmt.Errorf("checksum read: %w", err)
	}
	rec.Checksum = hex.EncodeToString(hasher.Sum(nil))

	// 第二阶段：回退到文件头，解析格式与分辨率。
	if _, err := f.Seek(0, 0); err != nil {
		return rec, fmt.Errorf("seek: %w", err)
	}
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		rec.Status = model.StatusInvalid
		rec.Reason = fmt.Sprintf("image decode: %v", err)
		return rec, nil
	}
	rec.Format = format
	rec.Width = cfg.Width
	rec.Height = cfg.Height

	// 第三阶段：分辨率筛查。
	if s.cfg.MinWidth > 0 && rec.Width < s.cfg.MinWidth {
		rec.Status = model.StatusInvalid
		rec.Reason = fmt.Sprintf("width %d below minimum %d", rec.Width, s.cfg.MinWidth)
		return rec, nil
	}
	if s.cfg.MinHeight > 0 && rec.Height < s.cfg.MinHeight {
		rec.Status = model.StatusInvalid
		rec.Reason = fmt.Sprintf("height %d below minimum %d", rec.Height, s.cfg.MinHeight)
		return rec, nil
	}

	return rec, nil
}
