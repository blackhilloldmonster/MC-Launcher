package save

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// World is one directory under saves/.
type World struct {
	DirName    string    `json:"dirName"`
	Name       string    `json:"name"`
	Mode       string    `json:"mode"`
	Version    string    `json:"version"`
	LastPlayed time.Time `json:"lastPlayed"`
	SizeBytes  int64     `json:"sizeBytes"`
	IconPath   string    `json:"iconPath"`
	Error      string    `json:"error"`
}

// ScanWorlds lists worlds containing level.dat, sorted by last played.
func ScanWorlds(savesDir string) ([]World, error) {
	entries, err := os.ReadDir(savesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []World{}, nil
		}
		return nil, err
	}
	var worlds []World
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(savesDir, entry.Name())
		levelPath := filepath.Join(dir, "level.dat")
		info, err := os.Stat(levelPath)
		if err != nil {
			continue
		}
		world := World{DirName: entry.Name(), Name: entry.Name(), LastPlayed: info.ModTime()}
		if level, err := ReadLevel(levelPath); err == nil {
			if level.Name != "" {
				world.Name = level.Name
			}
			world.Mode = level.Mode
			world.Version = level.Version
			if !level.LastPlayed.IsZero() {
				world.LastPlayed = level.LastPlayed
			}
		} else {
			world.Error = "信息读取失败"
		}
		world.SizeBytes, _ = dirSize(dir)
		icon := filepath.Join(dir, "icon.png")
		if _, err := os.Stat(icon); err == nil {
			world.IconPath = icon
		}
		worlds = append(worlds, world)
	}
	sort.Slice(worlds, func(i, j int) bool {
		return worlds[i].LastPlayed.After(worlds[j].LastPlayed)
	})
	return worlds, nil
}

func dirSize(root string) (int64, error) {
	var total int64
	err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// RenameWorld changes LevelName and keeps the directory name unchanged.
func RenameWorld(savesDir, dirName, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("世界名称不能为空")
	}
	if len([]rune(name)) > 64 {
		return fmt.Errorf("世界名称过长")
	}
	return WriteLevelName(filepath.Join(savesDir, dirName, "level.dat"), name)
}

// DeleteWorld moves a world directory into trashDir.
func DeleteWorld(savesDir, dirName, trashDir string) (string, error) {
	src := filepath.Join(savesDir, dirName)
	if _, err := os.Stat(src); err != nil {
		return "", err
	}
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(trashDir, dirName+"-"+time.Now().Format("20060102-150405"))
	for i := 1; ; i++ {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			break
		}
		target = filepath.Join(trashDir, fmt.Sprintf("%s-%s-%d", dirName, time.Now().Format("20060102-150405"), i))
	}
	if err := os.Rename(src, target); err != nil {
		return "", err
	}
	return target, nil
}
