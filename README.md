# 数字美术馆影像归档工具 (archive-tool)

面向数字美术馆上线前集中入库国家级美展成果影像的场景。以一份本地影像目录和一张参展艺术家/会员名录 CSV 为输入，对海量高清作品影像逐一做文件完整性校验与分辨率/格式筛查，再与名录比对补齐归属信息，自动隔离重复件、命名冲突、缺失元数据等异常，全程支持预演模式、幂等执行、断点续跑、失败重试与审计回滚。

## 用途

- **输入**：本地影像目录（JPG/JPEG/PNG/GIF）+ 参展艺术家及会员名录 CSV
- **处理**：SHA-256 完整性校验 → 格式/分辨率筛查 → 名录归属匹配 → 重复件去重 → 命名冲突检测 → 规范化归档
- **输出**：可交付归档目录、异常清单（`exceptions.json`）、完整审计报告（`report.json` + `audit.jsonl`）
- **保障**：预演模式、幂等执行、断点续跑、操作审计、一键回滚

## 构建与运行

### 本地构建

```bash
go build -o archive-tool ./cmd/archive
```

### 命令行参数

```
archive-tool [flags]

Flags:
  -config string    配置文件路径 (JSON)
  -input string     影像目录路径
  -manifest string  艺术家名录 CSV 路径
  -output string    输出目录路径
  -dry-run          预演模式（仅输出影响清单，不落盘）
  -link             使用硬链接代替复制（同文件系统时）
  -workers int      并发工作数（默认 4）
  -rollback string  从审计日志回滚操作
```

### 使用示例

预演模式——先查看影响清单，确认无误后再落盘：

```bash
./archive-tool -config config.json -dry-run
# 查看 output/impact.json 确认计划
./archive-tool -config config.json          # 正式落盘
```

断点续跑——中断后重新运行即可自动跳过已处理件：

```bash
./archive-tool -config config.json          # 中断后再次运行自动续跑
```

回滚——从审计日志撤销所有归档操作：

```bash
./archive-tool -rollback output/audit/audit.jsonl
```

### 配置文件示例

参见 `config.json`：

```json
{
  "input_dir": "./testdata/images",
  "manifest_file": "./testdata/artists.csv",
  "output_dir": "./output",
  "workers": 4,
  "min_width": 0,
  "min_height": 0,
  "extensions": [".jpg", ".jpeg", ".png", ".gif"],
  "dry_run": false,
  "link_mode": false
}
```

### 名录 CSV 格式

```csv
artist_id,name,category,region
A001,齐白石,参展艺术家,北京
M001,林风眠,会员,广东
```

工具通过艺术家姓名在文件名或相对路径中的子串匹配来归属影像。

## 输出结构

```
output/
├── archive/              # 规范化归档目录（按类别/艺术家组织）
│   └── 参展艺术家/
│       └── A001_齐白石/
│           └── 齐白石_水墨画_001.jpg
├── audit/
│   ├── audit.jsonl       # 逐条审计日志（JSON Lines）
│   └── report.json       # 汇总报告
├── state/
│   └── checkpoint.json   # 断点续跑状态
└── exceptions.json       # 异常清单
```

## Docker

```bash
# 构建（支持 amd64 / arm64）
docker build -t archive-tool .

# 运行——挂载数据与输出目录
docker run --rm \
  -v "$(pwd)/testdata/images:/images:ro" \
  -v "$(pwd)/testdata/artists.csv:/artists.csv:ro" \
  -v "$(pwd)/output:/output" \
  archive-tool -input /images -manifest /artists.csv -output /output

# 预演模式
docker run --rm \
  -v "$(pwd)/testdata/images:/images:ro" \
  -v "$(pwd)/testdata/artists.csv:/artists.csv:ro" \
  -v "$(pwd)/output:/output" \
  archive-tool -input /images -manifest /artists.csv -output /output -dry-run
```

多架构构建：

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t archive-tool .
```

## 测试

```bash
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发取消行为和失败恢复（断点续跑/回滚），全部使用临时目录自包含运行，不依赖外部服务。

## 技术说明

- 纯标准库实现，零外部依赖
- SHA-256 全文件校验确保完整性，`image.DecodeConfig` 读取头部获取格式与分辨率
- 归档复制采用「临时文件 + 原子重命名」保证写操作的原子性
- 断点状态采用原子写入（临时文件 + rename），中断不损坏状态文件
- 审计日志为 append-only JSON Lines，支持回滚
