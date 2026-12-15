package save

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func writeLevelFixture(t *testing.T, path string, nameTag Tag) {
	t.Helper()
	root := Compound{
		"Data": {Type: TagCompound, Value: Compound{
			"LevelName":  nameTag,
			"GameType":   {Type: TagInt, Value: int32(1)},
			"LastPlayed": {Type: TagLong, Value: int64(1700000000000)},
			"Version":    {Type: TagCompound, Value: Compound{"Name": {Type: TagString, Value: "1.16.5"}}},
			"Custom":     {Type: TagString, Value: "keep-me"},
		}},
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := writeRoot(gz, root); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "level.dat")
	writeLevelFixture(t, path, Tag{Type: TagString, Value: "河谷镇"})
	level, err := ReadLevel(path)
	if err != nil {
		t.Fatal(err)
	}
	if level.Name != "河谷镇" || level.Mode != "创造" || level.Version != "1.16.5" {
		t.Fatalf("level = %+v", level)
	}
}

func TestWriteLevelNamePreservesTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "level.dat")
	writeLevelFixture(t, path, Tag{Type: TagString, Value: "Old"})
	if err := WriteLevelName(path, "New"); err != nil {
		t.Fatal(err)
	}
	level, err := ReadLevel(path)
	if err != nil {
		t.Fatal(err)
	}
	if level.Name != "New" {
		t.Fatalf("name = %q", level.Name)
	}
	data := level.Root["Data"].Value.(Compound)
	if data["Custom"].Value != "keep-me" {
		t.Fatalf("custom tag lost: %#v", data["Custom"])
	}
	if _, err := os.Stat(path + "_old"); err != nil {
		t.Fatalf("level.dat_old missing: %v", err)
	}
}

func TestTextComponent(t *testing.T) {
	if got := textOf(Tag{Type: TagString, Value: `{"text":"World"}`}); got != "World" {
		t.Fatalf("text = %q", got)
	}
	if got := textOf(Tag{Type: TagCompound, Value: Compound{"text": {Type: TagString, Value: "Nested"}}}); got != "Nested" {
		t.Fatalf("compound text = %q", got)
	}
}
