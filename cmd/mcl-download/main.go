// Command mcl-download prints or executes the download plan for one version.
// It is a development tool for M1; the Wails UI will call the same packages.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"mc-launcher/internal/download"
	"mc-launcher/internal/meta"
)

func main() {
	log.SetFlags(0)
	versionsDir := flag.String("versions", "testdata/versions", "version fixture directory")
	versionID := flag.String("version", "1.16.5", "version id")
	arch := flag.String("arch", "x86", "rules arch: x86 or arm64")
	minecraftDir := flag.String("minecraft", filepath.Join(os.Getenv("HOME"), ".minecraft"), "shared Minecraft directory")
	includeAssets := flag.Bool("assets", false, "fetch assets index and include all asset objects")
	doDownload := flag.Bool("download", false, "actually download (default: print plan only)")
	concurrency := flag.Int("concurrency", 8, "download concurrency")
	flag.Parse()

	version, err := meta.LoadVersionDir(*versionsDir, *versionID)
	if err != nil {
		log.Fatalf("load version: %v", err)
	}
	env := meta.Environment{OS: "osx", Arch: *arch, OSVersion: "12.4", Features: map[string]bool{}}
	dirs := download.Dirs{
		MinecraftDir: *minecraftDir,
		LibrariesDir: filepath.Join(*minecraftDir, "libraries"),
		AssetsDir:    filepath.Join(*minecraftDir, "assets"),
		VersionsDir:  filepath.Join(*minecraftDir, "versions"),
	}
	files, err := download.PlanVersion(version, env, dirs)
	if err != nil {
		log.Fatalf("plan version: %v", err)
	}
	baseCount := len(files)
	if *includeAssets {
		if version.AssetIndex == nil || version.AssetIndex.URL == "" {
			log.Fatalf("version has no assets index")
		}
		cache := filepath.Join(dirs.AssetsDir, "indexes", version.AssetIndex.ID+".json")
		doc, err := download.FetchAssetIndex(context.Background(), http.DefaultClient, version.AssetIndex, cache)
		if err != nil {
			log.Fatalf("fetch assets index: %v", err)
		}
		assets, err := download.PlanAssets(doc, dirs.AssetsDir)
		if err != nil {
			log.Fatalf("plan assets: %v", err)
		}
		files = append(files, assets...)
		fmt.Printf("assets objects: %d\n", len(assets))
	}
	fmt.Printf("version=%s arch=%s files=%d (base=%d)\n", version.ID, *arch, len(files), baseCount)
	for i, file := range files {
		if i >= 12 {
			fmt.Printf("  ... %d more\n", len(files)-12)
			break
		}
		fmt.Printf("  %s\n", file.Path)
	}
	if !*doDownload {
		fmt.Println("dry run; pass -download to fetch")
		return
	}

	d := download.New(nil)
	d.Concurrency = *concurrency
	start := time.Now()
	d.Progress = func(p download.Progress) {
		if p.Done == p.Total || p.Done%25 == 0 {
			fmt.Printf("\r%d/%d files, %d/%d bytes", p.Done, p.Total, p.BytesDone, p.BytesTotal)
		}
	}
	if err := d.Download(context.Background(), files); err != nil {
		fmt.Println()
		log.Fatalf("download: %v", err)
	}
	fmt.Printf("\ndownloaded %d files in %s\n", len(files), time.Since(start).Round(time.Millisecond))
}
