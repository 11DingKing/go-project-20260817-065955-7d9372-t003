package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"digitalartmuseum/archive/internal/audit"
	"digitalartmuseum/archive/internal/config"
	"digitalartmuseum/archive/internal/pipeline"
)

func main() {
	var (
		configFile   string
		inputDir     string
		manifestFile string
		outputDir    string
		dryRun       bool
		linkMode     bool
		workers      int
		rollback     string
	)
	flag.StringVar(&configFile, "config", "", "配置文件路径 (JSON)")
	flag.StringVar(&inputDir, "input", "", "影像目录路径")
	flag.StringVar(&manifestFile, "manifest", "", "艺术家名录 CSV 路径")
	flag.StringVar(&outputDir, "output", "", "输出目录路径")
	flag.BoolVar(&dryRun, "dry-run", false, "预演模式（仅输出影响清单，不落盘）")
	flag.BoolVar(&linkMode, "link", false, "使用硬链接代替复制")
	flag.IntVar(&workers, "workers", 0, "并发工作数（0=使用默认值）")
	flag.StringVar(&rollback, "rollback", "", "从审计日志回滚操作")
	flag.Parse()

	if rollback != "" {
		result, err := audit.Rollback(rollback)
		if err != nil {
			fmt.Fprintf(os.Stderr, "rollback error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("rollback complete: %d files deleted, %d dirs removed, %d failures\n",
			result.DeletedFiles, result.RemovedDirs, result.FailedDeletions)
		return
	}

	cfg := config.Default()
	if configFile != "" {
		var err error
		cfg, err = config.Load(configFile)
		if err != nil {
			fatal(err)
		}
	}
	if inputDir != "" {
		cfg.InputDir = inputDir
	}
	if manifestFile != "" {
		cfg.ManifestFile = manifestFile
	}
	if outputDir != "" {
		cfg.OutputDir = outputDir
	}
	if dryRun {
		cfg.DryRun = true
	}
	if linkMode {
		cfg.LinkMode = true
	}
	if workers > 0 {
		cfg.Workers = workers
	}
	if err := cfg.Validate(); err != nil {
		fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "interrupt received, saving checkpoint and exiting...")
		cancel()
	}()

	p, err := pipeline.New(cfg)
	if err != nil {
		fatal(err)
	}

	report, err := p.Run(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
	}

	summary, _ := json.MarshalIndent(report.Summary, "", "  ")
	fmt.Printf("归档完成:\n%s\n", string(summary))
	if err != nil {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
