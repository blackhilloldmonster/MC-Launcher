// Package gameconfig reads and writes a per-instance Minecraft options.txt
// while preserving unknown keys and comments.
package gameconfig

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Document is a line-preserving options.txt document.
type Document struct {
	Path   string
	values map[string]string
	order  []string
	lines  []line
}

type line struct {
	key   string
	value string
	raw   string
}

// Load reads options.txt. A missing file is treated as an empty document.
func Load(path string) (*Document, error) {
	doc := &Document{Path: path, values: map[string]string{}}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return doc, nil
		}
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		raw := scanner.Text()
		doc.lines = append(doc.lines, line{raw: raw})
		key, value, ok := split(raw)
		if !ok {
			continue
		}
		doc.lines[len(doc.lines)-1].key = key
		doc.lines[len(doc.lines)-1].value = value
		if _, exists := doc.values[key]; !exists {
			doc.order = append(doc.order, key)
		}
		doc.values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return doc, nil
}

// Values returns a copy of all parsed key/value pairs.
func (d *Document) Values() map[string]string {
	out := make(map[string]string, len(d.values))
	for k, v := range d.values {
		out[k] = v
	}
	return out
}

// Key returns one value.
func (d *Document) Key(key string) string { return d.values[key] }

// Keys returns parsed keys in file order.
func (d *Document) Keys() []string { return append([]string(nil), d.order...) }

// Set updates a known options key. Unknown keys are rejected so a typo cannot
// silently corrupt the game configuration.
func (d *Document) Set(key, value string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("value contains a newline")
	}
	if !AllowedKey(key) {
		return fmt.Errorf("unsupported options key %q", key)
	}
	d.values[key] = value
	found := false
	for i := range d.lines {
		if d.lines[i].key == key {
			d.lines[i].value = value
			d.lines[i].raw = key + ":" + value
			found = true
		}
	}
	if found {
		return nil
	}
	d.order = append(d.order, key)
	d.lines = append(d.lines, line{key: key, value: value, raw: key + ":" + value})
	return nil
}

// SetMany applies several validated values.
func (d *Document) SetMany(values map[string]string) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := d.Set(key, values[key]); err != nil {
			return err
		}
	}
	return nil
}

// Save writes the document atomically and keeps one previous copy as .bak.
func (d *Document) Save() error {
	if d.Path == "" {
		return fmt.Errorf("options path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(d.Path), 0o755); err != nil {
		return err
	}
	if existing, err := os.ReadFile(d.Path); err == nil {
		_ = os.WriteFile(d.Path+".bak", existing, 0o644)
	}
	var b strings.Builder
	for _, l := range d.lines {
		b.WriteString(l.raw)
		b.WriteByte('\n')
	}
	tmp := d.Path + ".tmp-" + time.Now().Format("20060102-150405.000000000")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, d.Path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ValidateKey rejects keys that cannot be safely represented in options.txt.
func ValidateKey(key string) error {
	if key == "" || strings.ContainsAny(key, ":\r\n") {
		return fmt.Errorf("invalid options key %q", key)
	}
	return nil
}

// AllowedKey limits writes to known game settings and key bindings.
func AllowedKey(key string) bool {
	if strings.HasPrefix(key, "key_") {
		return true
	}
	_, ok := allowedSettings[key]
	return ok
}

var allowedSettings = map[string]bool{
	"lang": true, "renderDistance": true, "guiScale": true, "fov": true,
	"gamma": true, "particles": true, "graphics": true, "maxFps": true,
	"mouseSensitivity": true, "invertYMouse": true, "fullscreen": true,
	"soundCategory_master": true, "soundCategory_music": true,
	"soundCategory_blocks": true, "soundCategory_hostile": true,
	"soundCategory_neutral": true, "soundCategory_players": true,
	"soundCategory_weather": true, "soundCategory_ambient": true,
	"resourcePacks": true, "incompatibleResourcePacks": true,
	"showSubtitles": true, "autoJump": true, "sneakToggle": true,
	"toggleCrouch": true, "toggleSprint": true, "chatOpacity": true,
	"chatScale": true, "chatWidth": true, "chatHeightFocused": true,
	"chatHeightUnfocused": true, "chatVisibility": true, "chatColors": true,
	"backgroundForChatOnly": true, "reducedDebugInfo": true,
	"enableVsync": true, "useVbo": true, "renderClouds": true,
	"entityShadows": true, "bobView": true, "screenEffectScale": true,
	"fovEffectScale": true, "darkMojangStudiosBackground": true,
}

func split(raw string) (string, string, bool) {
	idx := strings.IndexByte(raw, ':')
	if idx <= 0 {
		return "", "", false
	}
	return raw[:idx], raw[idx+1:], true
}
