// Package save reads and writes Minecraft world metadata and backups.
package save

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TagType is an NBT tag id.
type TagType byte

const (
	TagEnd       TagType = 0
	TagByte      TagType = 1
	TagShort     TagType = 2
	TagInt       TagType = 3
	TagLong      TagType = 4
	TagFloat     TagType = 5
	TagDouble    TagType = 6
	TagByteArray TagType = 7
	TagString    TagType = 8
	TagList      TagType = 9
	TagCompound  TagType = 10
	TagIntArray  TagType = 11
	TagLongArray TagType = 12
)

// Tag is one generic NBT tag. Compound values use Compound, lists use []Tag.
type Tag struct {
	Type  TagType
	Name  string
	Value any
}

// Compound preserves all unknown tags read from level.dat.
type Compound map[string]Tag

// Level is the subset of level.dat used by the launcher.
type Level struct {
	Root       Compound
	Name       string
	Mode       string
	LastPlayed time.Time
	Version    string
}

// ReadLevel reads a gzip-compressed level.dat.
func ReadLevel(path string) (*Level, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	root, err := readRoot(gz)
	if err != nil {
		return nil, err
	}
	dataTag, ok := root["Data"]
	if !ok {
		return nil, fmt.Errorf("level.dat has no Data tag")
	}
	data, ok := dataTag.Value.(Compound)
	if !ok {
		return nil, fmt.Errorf("level.dat Data is not a compound")
	}
	level := &Level{Root: root}
	if tag, ok := data["LevelName"]; ok {
		level.Name = textOf(tag)
	}
	if tag, ok := data["GameType"]; ok {
		if value, ok := tag.Value.(int32); ok {
			level.Mode = gameMode(value)
		}
	}
	if tag, ok := data["LastPlayed"]; ok {
		if value, ok := tag.Value.(int64); ok && value > 0 {
			level.LastPlayed = time.UnixMilli(value)
		}
	}
	if tag, ok := data["Version"]; ok {
		if version, ok := tag.Value.(Compound); ok {
			if name, ok := version["Name"]; ok {
				level.Version, _ = name.Value.(string)
			}
		}
	}
	return level, nil
}

// WriteLevelName updates LevelName and writes level.dat atomically.
func WriteLevelName(path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		return err
	}
	root, err := readRoot(gz)
	_ = gz.Close()
	_ = f.Close()
	if err != nil {
		return err
	}
	dataTag, ok := root["Data"]
	if !ok {
		return fmt.Errorf("level.dat has no Data tag")
	}
	data, ok := dataTag.Value.(Compound)
	if !ok {
		return fmt.Errorf("level.dat has no Data compound")
	}
	if old, ok := data["LevelName"]; ok && old.Type == TagCompound {
		component, _ := old.Value.(Compound)
		if component == nil {
			component = Compound{}
		}
		component["text"] = Tag{Type: TagString, Value: name}
		data["LevelName"] = Tag{Type: TagCompound, Value: component}
	} else {
		data["LevelName"] = Tag{Type: TagString, Value: name}
	}
	old, err := os.ReadFile(path)
	if err == nil {
		_ = os.WriteFile(path+"_old", old, 0o644)
	}
	var buf bytes.Buffer
	gzOut := gzip.NewWriter(&buf)
	if err := writeRoot(gzOut, root); err != nil {
		_ = gzOut.Close()
		return err
	}
	if err := gzOut.Close(); err != nil {
		return err
	}
	return writeAtomic(path, buf.Bytes())
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".level-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func textOf(tag Tag) string {
	if value, ok := tag.Value.(string); ok {
		return textFromJSON(value)
	}
	if compound, ok := tag.Value.(Compound); ok {
		if text, ok := compound["text"].Value.(string); ok {
			return text
		}
	}
	return ""
}

func textFromJSON(value string) string {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "{") {
		return value
	}
	var payload struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err == nil && payload.Text != "" {
		return payload.Text
	}
	return value
}

func gameMode(value int32) string {
	switch value {
	case 0:
		return "生存"
	case 1:
		return "创造"
	case 2:
		return "冒险"
	case 3:
		return "旁观"
	default:
		return "未知"
	}
}

func readRoot(r io.Reader) (Compound, error) {
	reader := &nbtReader{r: r}
	typ, err := reader.byte()
	if err != nil {
		return nil, err
	}
	if TagType(typ) != TagCompound {
		return nil, fmt.Errorf("root tag is %d, want compound", typ)
	}
	if _, err := reader.string(); err != nil {
		return nil, err
	}
	value, err := reader.compound()
	if err != nil {
		return nil, err
	}
	return value, nil
}

func writeRoot(w io.Writer, root Compound) error {
	writer := &nbtWriter{w: w}
	if err := writer.byte(byte(TagCompound)); err != nil {
		return err
	}
	if err := writer.string(""); err != nil {
		return err
	}
	return writer.compound(root)
}

type nbtReader struct {
	r io.Reader
}

func (r *nbtReader) byte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(r.r, b[:])
	return b[0], err
}

func (r *nbtReader) int16() (int16, error) {
	var b [2]byte
	_, err := io.ReadFull(r.r, b[:])
	return int16(binary.BigEndian.Uint16(b[:])), err
}

func (r *nbtReader) int32() (int32, error) {
	var b [4]byte
	_, err := io.ReadFull(r.r, b[:])
	return int32(binary.BigEndian.Uint32(b[:])), err
}

func (r *nbtReader) int64() (int64, error) {
	var b [8]byte
	_, err := io.ReadFull(r.r, b[:])
	return int64(binary.BigEndian.Uint64(b[:])), err
}

func (r *nbtReader) string() (string, error) {
	length, err := r.int16()
	if err != nil {
		return "", err
	}
	if length < 0 {
		return "", fmt.Errorf("invalid NBT string length %d", length)
	}
	buf := make([]byte, length)
	_, err = io.ReadFull(r.r, buf)
	return string(buf), err
}

func (r *nbtReader) compound() (Compound, error) {
	out := Compound{}
	for {
		typ, err := r.byte()
		if err != nil {
			return nil, err
		}
		if TagType(typ) == TagEnd {
			return out, nil
		}
		name, err := r.string()
		if err != nil {
			return nil, err
		}
		value, err := r.value(TagType(typ))
		if err != nil {
			return nil, err
		}
		out[name] = Tag{Type: TagType(typ), Name: name, Value: value}
	}
}

func (r *nbtReader) value(typ TagType) (any, error) {
	switch typ {
	case TagByte:
		b, err := r.byte()
		return int8(b), err
	case TagShort:
		v, err := r.int16()
		return v, err
	case TagInt:
		v, err := r.int32()
		return v, err
	case TagLong:
		v, err := r.int64()
		return v, err
	case TagFloat:
		v, err := r.int32()
		return math.Float32frombits(uint32(v)), err
	case TagDouble:
		v, err := r.int64()
		return math.Float64frombits(uint64(v)), err
	case TagByteArray:
		n, err := r.int32()
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 1<<26 {
			return nil, fmt.Errorf("invalid byte array length %d", n)
		}
		buf := make([]byte, n)
		_, err = io.ReadFull(r.r, buf)
		return buf, err
	case TagString:
		return r.string()
	case TagList:
		elementType, err := r.byte()
		if err != nil {
			return nil, err
		}
		n, err := r.int32()
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 1<<20 {
			return nil, fmt.Errorf("invalid list length %d", n)
		}
		out := make([]Tag, n)
		for i := range out {
			value, err := r.value(TagType(elementType))
			if err != nil {
				return nil, err
			}
			out[i] = Tag{Type: TagType(elementType), Value: value}
		}
		return out, nil
	case TagCompound:
		return r.compound()
	case TagIntArray:
		n, err := r.int32()
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 1<<24 {
			return nil, fmt.Errorf("invalid int array length %d", n)
		}
		out := make([]int32, n)
		for i := range out {
			out[i], err = r.int32()
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	case TagLongArray:
		n, err := r.int32()
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 1<<24 {
			return nil, fmt.Errorf("invalid long array length %d", n)
		}
		out := make([]int64, n)
		for i := range out {
			out[i], err = r.int64()
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported NBT tag type %d", typ)
	}
}

type nbtWriter struct {
	w io.Writer
}

func (w *nbtWriter) byte(value byte) error {
	_, err := w.w.Write([]byte{value})
	return err
}

func (w *nbtWriter) int16(value int16) error {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], uint16(value))
	_, err := w.w.Write(b[:])
	return err
}

func (w *nbtWriter) int32(value int32) error {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(value))
	_, err := w.w.Write(b[:])
	return err
}

func (w *nbtWriter) int64(value int64) error {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(value))
	_, err := w.w.Write(b[:])
	return err
}

func (w *nbtWriter) string(value string) error {
	if len(value) > 1<<16-1 {
		return fmt.Errorf("NBT string too long")
	}
	if err := w.int16(int16(len(value))); err != nil {
		return err
	}
	_, err := io.WriteString(w.w, value)
	return err
}

func (w *nbtWriter) compound(value Compound) error {
	for name, tag := range value {
		if err := w.byte(byte(tag.Type)); err != nil {
			return err
		}
		if err := w.string(name); err != nil {
			return err
		}
		if err := w.value(tag); err != nil {
			return err
		}
	}
	return w.byte(byte(TagEnd))
}

func (w *nbtWriter) value(tag Tag) error {
	switch tag.Type {
	case TagByte:
		return w.byte(byte(tag.Value.(int8)))
	case TagShort:
		return w.int16(tag.Value.(int16))
	case TagInt:
		return w.int32(tag.Value.(int32))
	case TagLong:
		return w.int64(tag.Value.(int64))
	case TagFloat:
		return w.int32(int32(math.Float32bits(tag.Value.(float32))))
	case TagDouble:
		return w.int64(int64(math.Float64bits(tag.Value.(float64))))
	case TagByteArray:
		value := tag.Value.([]byte)
		if err := w.int32(int32(len(value))); err != nil {
			return err
		}
		_, err := w.w.Write(value)
		return err
	case TagString:
		return w.string(tag.Value.(string))
	case TagList:
		list := tag.Value.([]Tag)
		elementType := TagEnd
		if len(list) > 0 {
			elementType = list[0].Type
		}
		if err := w.byte(byte(elementType)); err != nil {
			return err
		}
		if err := w.int32(int32(len(list))); err != nil {
			return err
		}
		for _, item := range list {
			if err := w.value(item); err != nil {
				return err
			}
		}
		return nil
	case TagCompound:
		return w.compound(tag.Value.(Compound))
	case TagIntArray:
		value := tag.Value.([]int32)
		if err := w.int32(int32(len(value))); err != nil {
			return err
		}
		for _, item := range value {
			if err := w.int32(item); err != nil {
				return err
			}
		}
		return nil
	case TagLongArray:
		value := tag.Value.([]int64)
		if err := w.int32(int32(len(value))); err != nil {
			return err
		}
		for _, item := range value {
			if err := w.int64(item); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported NBT tag type %d", tag.Type)
	}
}
