package manifest

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"digitalartmuseum/archive/internal/model"
)

// Manifest 是解析后的参展艺术家及会员名录，提供按姓名与 ID 检索。
type Manifest struct {
	artists []model.Artist
	byName  map[string]model.Artist
	byID    map[string]model.Artist
}

// Load 从 CSV 文件加载名录。
func Load(path string) (*Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open manifest: %w", err)
	}
	defer f.Close()
	return LoadFromReader(f)
}

// LoadFromReader 从任意 reader 加载 CSV 名录。
func LoadFromReader(r io.Reader) (*Manifest, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1

	headers, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read manifest header: %w", err)
	}
	idx := buildHeaderIndex(headers)

	m := &Manifest{
		byName: make(map[string]model.Artist),
		byID:   make(map[string]model.Artist),
	}

	lineNo := 1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read manifest row %d: %w", lineNo, err)
		}
		lineNo++

		artist := parseArtist(rec, idx)
		if artist.ID == "" || artist.Name == "" {
			continue
		}
		if artist.Category == "" {
			artist.Category = model.CategoryUnknown
		}
		m.artists = append(m.artists, artist)
		m.byName[artist.Name] = artist
		m.byID[artist.ID] = artist
	}

	// 按姓名长度降序排列，匹配时优先返回最长命中。
	sort.SliceStable(m.artists, func(i, j int) bool {
		return len(m.artists[i].Name) > len(m.artists[j].Name)
	})

	return m, nil
}

func buildHeaderIndex(headers []string) map[string]int {
	idx := make(map[string]int, len(headers))
	for i, h := range headers {
		idx[strings.TrimSpace(strings.ToLower(h))] = i
	}
	return idx
}

func parseArtist(rec []string, idx map[string]int) model.Artist {
	var a model.Artist
	if i, ok := idx["artist_id"]; ok && i < len(rec) {
		a.ID = strings.TrimSpace(rec[i])
	}
	if i, ok := idx["name"]; ok && i < len(rec) {
		a.Name = strings.TrimSpace(rec[i])
	}
	if i, ok := idx["category"]; ok && i < len(rec) {
		a.Category = model.ArtistCategory(strings.TrimSpace(rec[i]))
	}
	if i, ok := idx["region"]; ok && i < len(rec) {
		a.Region = strings.TrimSpace(rec[i])
	}
	return a
}

// Artists 返回全部艺术家记录。
func (m *Manifest) Artists() []model.Artist { return m.artists }

// Len 返回名录中艺术家数量。
func (m *Manifest) Len() int { return len(m.artists) }

// FindByName 按精确姓名检索艺术家。
func (m *Manifest) FindByName(name string) (model.Artist, bool) {
	a, ok := m.byName[name]
	return a, ok
}

// FindByID 按艺术家 ID 检索。
func (m *Manifest) FindByID(id string) (model.Artist, bool) {
	a, ok := m.byID[id]
	return a, ok
}

// MatchByFilename 在文件名（去掉扩展名后）中搜索艺术家姓名子串，
// 返回最长命中以保证「张三」不会误匹配「张三丰」。
func (m *Manifest) MatchByFilename(filename string) (model.Artist, bool) {
	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	for _, a := range m.artists {
		if a.Name != "" && strings.Contains(base, a.Name) {
			return a, true
		}
	}
	return model.Artist{}, false
}

// MatchByPath 在完整相对路径（含目录名）中搜索艺术家姓名子串。
func (m *Manifest) MatchByPath(relPath string) (model.Artist, bool) {
	for _, a := range m.artists {
		if a.Name != "" && strings.Contains(relPath, a.Name) {
			return a, true
		}
	}
	return model.Artist{}, false
}
