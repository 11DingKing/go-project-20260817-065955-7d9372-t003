package model

import "time"

// ArtistCategory 标识艺术家在美展体系中的类别。
type ArtistCategory string

const (
	CategoryExhibitor ArtistCategory = "参展艺术家"
	CategoryMember    ArtistCategory = "会员"
	CategoryUnknown   ArtistCategory = "未分类"
)

// Artist 描述名录中的一条艺术家记录。
type Artist struct {
	ID       string         `json:"artist_id"`
	Name     string         `json:"name"`
	Category ArtistCategory `json:"category"`
	Region   string         `json:"region"`
}

// RecordStatus 表示一件影像在归档流水线中的处理状态。
type RecordStatus string

const (
	StatusPending         RecordStatus = "pending"
	StatusArchived        RecordStatus = "archived"
	StatusDuplicate       RecordStatus = "duplicate"
	StatusConflict        RecordStatus = "conflict"
	StatusMissingMetadata RecordStatus = "missing_metadata"
	StatusInvalid         RecordStatus = "invalid"
	StatusError           RecordStatus = "error"
	StatusSkipped         RecordStatus = "skipped"
)

// IsException 判断该状态是否属于需要人工复核的异常。
func (s RecordStatus) IsException() bool {
	switch s {
	case StatusDuplicate, StatusConflict, StatusMissingMetadata, StatusInvalid, StatusError:
		return true
	default:
		return false
	}
}

// ImageRecord 是单件影像在整条流水线中的完整数据载体。
type ImageRecord struct {
	SourcePath  string         `json:"source_path"`
	FileName    string         `json:"file_name"`
	RelPath     string         `json:"rel_path"`
	Format      string         `json:"format"`
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	Checksum    string         `json:"checksum"`
	FileSize    int64          `json:"file_size"`
	ModTime     time.Time      `json:"mod_time"`
	ArtistID    string         `json:"artist_id,omitempty"`
	ArtistName  string         `json:"artist_name,omitempty"`
	Category    ArtistCategory `json:"category,omitempty"`
	Status      RecordStatus   `json:"status"`
	Reason      string         `json:"reason,omitempty"`
	TargetPath  string         `json:"target_path,omitempty"`
	ProcessedAt time.Time      `json:"processed_at,omitempty"`
}
