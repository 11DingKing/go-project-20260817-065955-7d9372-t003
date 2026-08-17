package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"digitalartmuseum/archive/internal/archive"
	"digitalartmuseum/archive/internal/audit"
	"digitalartmuseum/archive/internal/config"
	"digitalartmuseum/archive/internal/manifest"
	"digitalartmuseum/archive/internal/model"
	"digitalartmuseum/archive/internal/scan"
	"digitalartmuseum/archive/internal/state"
)

// Pipeline 编排完整的影像归档流水线。
type Pipeline struct {
	cfg      *config.Config
	manifest *manifest.Manifest
	scanner  *scan.Scanner
	archiver *archive.Archiver
	state    *state.Checkpoint
	logger   *audit.Logger
}

// New 根据配置构建流水线，加载名录与检查点，创建审计日志。
func New(cfg *config.Config) (*Pipeline, error) {
	m, err := manifest.Load(cfg.ManifestFile)
	if err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}

	cpPath := filepath.Join(cfg.StateDir, "checkpoint.json")
	cp, err := state.Load(cpPath)
	if err != nil {
		return nil, fmt.Errorf("load checkpoint: %w", err)
	}

	logger, err := audit.NewLogger(cfg.AuditLog)
	if err != nil {
		return nil, fmt.Errorf("create audit logger: %w", err)
	}

	sc := scan.New(scan.Config{
		RootDir:    cfg.InputDir,
		Extensions: cfg.Extensions,
		MinWidth:   cfg.MinWidth,
		MinHeight:  cfg.MinHeight,
		Workers:    cfg.Workers,
	})

	ar := archive.New(archive.Config{
		OutputDir: cfg.OutputDir,
		Manifest:  m,
		DryRun:    cfg.DryRun,
		LinkMode:  cfg.LinkMode,
	}, logger)

	return &Pipeline{
		cfg:      cfg,
		manifest: m,
		scanner:  sc,
		archiver: ar,
		state:    cp,
		logger:   logger,
	}, nil
}

// Run 执行完整流水线：扫描 → 归档 → 检查点 → 报告。
// ctx 取消时保存当前进度并返回，下次运行可从断点续跑。
func (p *Pipeline) Run(ctx context.Context) (*audit.Report, error) {
	startedAt := time.Now()

	// 阶段一：并发扫描。
	records, err := p.scanner.Scan(ctx)
	if err != nil {
		p.state.Save()
		p.logger.Flush()
		p.logger.Close()
		return nil, fmt.Errorf("scan: %w", err)
	}

	// 阶段二：逐条归档（串行，保证检查点与审计一致）。
	for i := range records {
		if ctx.Err() != nil {
			break
		}
		rec := &records[i]

		// 幂等：检查点中已完成的件跳过。
		if p.state.IsProcessed(rec.SourcePath, rec.Checksum) {
			rec.Status = model.StatusSkipped
			rec.Reason = "already processed (checkpoint)"
			_ = p.logger.Log(audit.Entry{
				Op:     audit.OpSkip,
				Source: rec.SourcePath,
				Detail: "checkpoint hit",
			})
			continue
		}

		if err := p.archiver.Process(rec); err != nil {
			rec.Status = model.StatusError
			rec.Reason = err.Error()
			_ = p.logger.Log(audit.Entry{
				Op:     audit.OpException,
				Source: rec.SourcePath,
				Status: string(model.StatusError),
				Detail: err.Error(),
			})
		}

		// 仅在落盘模式下更新检查点（预演不产生实际文件）。
		if !p.cfg.DryRun {
			p.state.MarkProcessed(rec.SourcePath, state.FileState{
				Checksum:    rec.Checksum,
				Status:      string(rec.Status),
				TargetPath:  rec.TargetPath,
				ProcessedAt: time.Now(),
			})
		}

		// 每 100 件刷写一次检查点，保证中断后损失可控。
		if !p.cfg.DryRun && (i+1)%100 == 0 {
			p.state.Save()
			p.logger.Flush()
		}
	}

	// 中断后剩余未处理件标记为 skipped。
	if ctx.Err() != nil {
		for i := range records {
			if records[i].Status == model.StatusPending {
				records[i].Status = model.StatusSkipped
				records[i].Reason = "interrupted"
			}
		}
	}

	// 阶段三：持久化检查点与审计。
	p.state.Save()
	p.logger.Flush()
	p.logger.Close()

	finishedAt := time.Now()
	report := audit.GenerateReport(records, startedAt, finishedAt,
		p.cfg.DryRun, p.cfg.InputDir, p.cfg.OutputDir, p.manifest.Len())

	// 阶段四：写出报告与异常清单。
	if p.cfg.DryRun {
		p.writeImpact(report)
	} else {
		p.writeReport(report)
		p.writeExceptions(records)
	}

	return report, nil
}

func (p *Pipeline) writeReport(report *audit.Report) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(p.cfg.ReportFile), 0o755)
	os.WriteFile(p.cfg.ReportFile, data, 0o644)
}

func (p *Pipeline) writeExceptions(records []model.ImageRecord) {
	var exceptions []model.ImageRecord
	for _, rec := range records {
		if rec.Status.IsException() {
			exceptions = append(exceptions, rec)
		}
	}
	data, err := json.MarshalIndent(exceptions, "", "  ")
	if err != nil {
		return
	}
	path := filepath.Join(p.cfg.OutputDir, "exceptions.json")
	os.MkdirAll(p.cfg.OutputDir, 0o755)
	os.WriteFile(path, data, 0o644)
}

func (p *Pipeline) writeImpact(report *audit.Report) {
	os.MkdirAll(p.cfg.OutputDir, 0o755)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(filepath.Join(p.cfg.OutputDir, "impact.json"), data, 0o644)
}
