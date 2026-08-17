package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FileState 记录单个源文件的处理状态。
type FileState struct {
	Checksum    string    `json:"checksum"`
	Status      string    `json:"status"`
	TargetPath  string    `json:"target_path"`
	ProcessedAt time.Time `json:"processed_at"`
}

// Checkpoint 是可持久化的断点状态，支持中断后续跑。
type Checkpoint struct {
	Version   string               `json:"version"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
	Files     map[string]FileState `json:"files"`

	mu   sync.Mutex
	path string
}

// New 创建空检查点，path 指定持久化位置。
func New(path string) *Checkpoint {
	return &Checkpoint{
		Version:   "1.0",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Files:     make(map[string]FileState),
		path:      path,
	}
}

// Load 从文件加载检查点；文件不存在时返回空检查点。
func Load(path string) (*Checkpoint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return New(path), nil
		}
		return nil, fmt.Errorf("read checkpoint: %w", err)
	}
	cp := &Checkpoint{}
	if err := json.Unmarshal(data, cp); err != nil {
		return nil, fmt.Errorf("parse checkpoint: %w", err)
	}
	if cp.Files == nil {
		cp.Files = make(map[string]FileState)
	}
	cp.path = path
	return cp, nil
}

// Save 以「临时文件 + 原子重命名」持久化检查点。
func (cp *Checkpoint) Save() error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	cp.UpdatedAt = time.Now()
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal checkpoint: %w", err)
	}
	dir := filepath.Dir(cp.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir checkpoint dir: %w", err)
	}
	tmp := cp.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write checkpoint: %w", err)
	}
	if err := os.Rename(tmp, cp.path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename checkpoint: %w", err)
	}
	return nil
}

// IsProcessed 判断源文件是否已完成处理（幂等检查）。
//
// 已归档件要求目标文件仍存在；重复、冲突、缺失元数据、无效等
// 确定性异常直接判定为已处理（重跑结果不变）。仅 error 和
// pending 状态需要重新处理。
func (cp *Checkpoint) IsProcessed(sourcePath, checksum string) bool {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	fs, ok := cp.Files[sourcePath]
	if !ok {
		return false
	}
	if fs.Checksum != checksum {
		return false
	}
	switch fs.Status {
	case "archived":
		if fs.TargetPath != "" {
			if _, err := os.Stat(fs.TargetPath); err != nil {
				return false
			}
		}
		return true
	case "duplicate", "conflict", "missing_metadata", "invalid", "skipped":
		return true
	default:
		return false
	}
}

// MarkProcessed 记录源文件的处理结果。
func (cp *Checkpoint) MarkProcessed(sourcePath string, fs FileState) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.Files[sourcePath] = fs
}

// Count 返回已记录的文件数。
func (cp *Checkpoint) Count() int {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return len(cp.Files)
}

// Status 返回源文件记录的状态字符串；不存在时返回空串。
func (cp *Checkpoint) Status(sourcePath string) string {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	if fs, ok := cp.Files[sourcePath]; ok {
		return fs.Status
	}
	return ""
}
