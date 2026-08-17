package manifest

import (
	"strings"
	"testing"

	"digitalartmuseum/archive/internal/model"
)

func TestLoadFromReader_Valid(t *testing.T) {
	csvData := "artist_id,name,category,region\n" +
		"A001,齐白石,参展艺术家,北京\n" +
		"M001,林风眠,会员,广东\n"
	m, err := LoadFromReader(strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("LoadFromReader: %v", err)
	}
	if m.Len() != 2 {
		t.Fatalf("expected 2 artists, got %d", m.Len())
	}
	a, ok := m.FindByName("齐白石")
	if !ok || a.ID != "A001" || a.Category != model.CategoryExhibitor {
		t.Fatalf("unexpected artist: %+v ok=%v", a, ok)
	}
}

func TestLoadFromReader_SkipsIncompleteRows(t *testing.T) {
	csvData := "artist_id,name,category,region\n" +
		"A001,齐白石,参展艺术家,北京\n" +
		",无名,,\n" +
		"M001,林风眠,会员,广东\n"
	m, err := LoadFromReader(strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("LoadFromReader: %v", err)
	}
	if m.Len() != 2 {
		t.Fatalf("expected 2 artists (incomplete row skipped), got %d", m.Len())
	}
}

func TestMatchByFilename_LongestWins(t *testing.T) {
	csvData := "artist_id,name,category,region\n" +
		"A001,张三,参展艺术家,北京\n" +
		"A002,张三丰,参展艺术家,四川\n"
	m, _ := LoadFromReader(strings.NewReader(csvData))

	a, ok := m.MatchByFilename("张三丰_山水_1990.jpg")
	if !ok {
		t.Fatal("expected match")
	}
	if a.ID != "A002" {
		t.Fatalf("expected A002 (longest match), got %s", a.ID)
	}
}

func TestMatchByFilename_NoMatch(t *testing.T) {
	csvData := "artist_id,name,category,region\n" +
		"A001,齐白石,参展艺术家,北京\n"
	m, _ := LoadFromReader(strings.NewReader(csvData))

	_, ok := m.MatchByFilename("未知作者_作品.jpg")
	if ok {
		t.Fatal("expected no match for unknown artist")
	}
}
