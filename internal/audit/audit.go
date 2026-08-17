package audit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"digitalartmuseum/archive/internal/model"
)

// OpType 标识审计日志中的操作类型。
type OpType string

const (
	OpCopy      OpType = "copy"
	OpLink      OpType = "link"
	OpException OpType = "exception"
	OpSkip      OpType = "skip"
	OpPlan      OpType = "plan"
	OpDelete    OpType = "delete"
)

// Entry 是一条审计日志记录。
type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Op        OpType    `json:"op"`
	Source    string    `json:"source,omitempty"`
	Target    string    `json:"target,omitempty"`
	Checksum  string    `json:"checksum,omitempty"`
	Status    string    `json:"status,omitempty"`
	Detail    string    `json:"detail,omitempty"`
}

// Logger 是 append-only JSON Lines 审计日志写入器。
type Logger struct {
	mu     sync.Mutex
	path   string
	file   *os.File
	writer *bufio.Writer
}

// NewLogger 创建并打开审计日志文件。
func NewLogger(path string) (*Logger, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir audit dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open audit log: %w", err)
	}
	return &Logger{
		path:   path,
		file:   f,
		writer: bufio.NewWriter(f),
	}, nil
}

// Log 追加一条审计记录。
func (l *Logger) Log(entry Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal audit entry: %w", err)
	}
	if _, err := l.writer.Write(data); err != nil {
		return fmt.Errorf("write audit entry: %w", err)
	}
	if err := l.writer.WriteByte('\n'); err != nil {
		return fmt.Errorf("write newline: %w", err)
	}
	return nil
}

// Flush 将缓冲区刷入磁盘。
func (l *Logger) Flush() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.writer.Flush()
}

// Close 刷新缓冲并关闭文件。
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.writer.Flush(); err != nil {
		l.file.Close()
		return err
	}
	return l.file.Close()
}

// Path 返回日志文件路径。
func (l *Logger) Path() string { return l.path }

// Summary 汇总各状态计数。
type Summary struct {
	Total           int `json:"total"`
	Archived        int `json:"archived"`
	Duplicates      int `json:"duplicates"`
	Conflicts       int `json:"conflicts"`
	MissingMetadata int `json:"missing_metadata"`
	Invalid         int `json:"invalid"`
	Errors          int `json:"errors"`
	Skipped         int `json:"skipped"`
}

// ExceptionEntry 是异常清单中的一条精简记录。
type ExceptionEntry struct {
	SourcePath string `json:"source_path"`
	FileName   string `json:"file_name"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	Checksum   string `json:"checksum,omitempty"`
	ArtistName string `json:"artist_name,omitempty"`
}

// Report 是完整的审计报告。
type Report struct {
	Mode            string           `json:"mode"`
	StartedAt       time.Time        `json:"started_at"`
	FinishedAt      time.Time        `json:"finished_at"`
	Duration        string           `json:"duration"`
	InputDir        string           `json:"input_dir"`
	OutputDir       string           `json:"output_dir"`
	ManifestArtists int              `json:"manifest_artists"`
	Summary         Summary          `json:"summary"`
	Exceptions      []ExceptionEntry `json:"exceptions,omitempty"`
}

// GenerateReport 从影像记录列表生成审计报告。
func GenerateReport(records []model.ImageRecord, startedAt, finishedAt time.Time, dryRun bool, inputDir, outputDir string, artistCount int) *Report {
	r := &Report{
		Mode:            "commit",
		StartedAt:       startedAt,
		FinishedAt:      finishedAt,
		Duration:        finishedAt.Sub(startedAt).String(),
		InputDir:        inputDir,
		OutputDir:       outputDir,
		ManifestArtists: artistCount,
	}
	if dryRun {
		r.Mode = "dry-run"
	}
	for _, rec := range records {
		r.Summary.Total++
		switch rec.Status {
		case model.StatusArchived:
			r.Summary.Archived++
		case model.StatusDuplicate:
			r.Summary.Duplicates++
			r.Exceptions = append(r.Exceptions, toException(rec))
		case model.StatusConflict:
			r.Summary.Conflicts++
			r.Exceptions = append(r.Exceptions, toException(rec))
		case model.StatusMissingMetadata:
			r.Summary.MissingMetadata++
			r.Exceptions = append(r.Exceptions, toException(rec))
		case model.StatusInvalid:
			r.Summary.Invalid++
			r.Exceptions = append(r.Exceptions, toException(rec))
		case model.StatusError:
			r.Summary.Errors++
			r.Exceptions = append(r.Exceptions, toException(rec))
		case model.StatusSkipped:
			r.Summary.Skipped++
		}
	}
	return r
}

func toException(rec model.ImageRecord) ExceptionEntry {
	return ExceptionEntry{
		SourcePath: rec.SourcePath,
		FileName:   rec.FileName,
		Status:     string(rec.Status),
		Reason:     rec.Reason,
		Checksum:   rec.Checksum,
		ArtistName: rec.ArtistName,
	}
}

// RollbackResult 记录回滚操作的结果。
type RollbackResult struct {
	DeletedFiles    int
	FailedDeletions int
	RemovedDirs     int
	Errors          []string
}

// Rollback 读取审计日志，逆序删除所有 copy/link 操作的目标文件并清理空目录。
func Rollback(auditLogPath string) (*RollbackResult, error) {
	f, err := os.Open(auditLogPath)
	if err != nil {
		return nil, fmt.Errorf("open audit log: %w", err)
	}
	defer f.Close()

	result := &RollbackResult{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 4*1024*1024)

	var targets []string
	for scanner.Scan() {
		var entry Entry
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			continue
		}
		if (entry.Op == OpCopy || entry.Op == OpLink) && entry.Target != "" {
			targets = append(targets, entry.Target)
		}
	}

	// LIFO 删除，后创建的先撤销。
	seen := make(map[string]bool)
	for i := len(targets) - 1; i >= 0; i-- {
		t := targets[i]
		if seen[t] {
			continue
		}
		seen[t] = true
		if err := os.Remove(t); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			result.FailedDeletions++
			result.Errors = append(result.Errors, fmt.Sprintf("delete %s: %v", t, err))
			continue
		}
		result.DeletedFiles++
	}

	// 清理由目标路径派生的空目录。
	dirs := make(map[string]bool)
	for _, t := range targets {
		dirs[filepath.Dir(t)] = true
	}
	for d := range dirs {
		result.RemovedDirs += cleanEmptyDirs(d)
	}

	return result, nil
}

func cleanEmptyDirs(dir string) int {
	removed := 0
	for {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			break
		}
		if err := os.Remove(dir); err != nil {
			break
		}
		removed++
		dir = filepath.Dir(dir)
	}
	return removed
}
