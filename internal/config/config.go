package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// Config 是工具的完整运行配置，可来自 JSON 文件或命令行参数覆盖。
type Config struct {
	InputDir     string   `json:"input_dir"`
	ManifestFile string   `json:"manifest_file"`
	OutputDir    string   `json:"output_dir"`
	StateDir     string   `json:"state_dir"`
	AuditLog     string   `json:"audit_log"`
	ReportFile   string   `json:"report_file"`
	DryRun       bool     `json:"dry_run"`
	LinkMode     bool     `json:"link_mode"`
	Workers      int      `json:"workers"`
	MinWidth     int      `json:"min_width"`
	MinHeight    int      `json:"min_height"`
	Extensions   []string `json:"extensions"`
}

// Default 返回带有合理默认值的配置。
func Default() *Config {
	return &Config{
		Workers:    4,
		MinWidth:   0,
		MinHeight:  0,
		Extensions: []string{".jpg", ".jpeg", ".png", ".gif"},
	}
}

// Load 从 JSON 文件加载并校验配置。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg := Default()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate 检查必填字段并填充派生默认值。
func (c *Config) Validate() error {
	if c.InputDir == "" {
		return fmt.Errorf("input_dir is required")
	}
	if c.ManifestFile == "" {
		return fmt.Errorf("manifest_file is required")
	}
	if c.OutputDir == "" {
		return fmt.Errorf("output_dir is required")
	}
	if c.Workers <= 0 {
		c.Workers = 4
	}
	if len(c.Extensions) == 0 {
		c.Extensions = []string{".jpg", ".jpeg", ".png", ".gif"}
	}
	if c.StateDir == "" {
		c.StateDir = c.OutputDir + "/state"
	}
	if c.AuditLog == "" {
		c.AuditLog = c.OutputDir + "/audit/audit.jsonl"
	}
	if c.ReportFile == "" {
		c.ReportFile = c.OutputDir + "/audit/report.json"
	}
	return nil
}
