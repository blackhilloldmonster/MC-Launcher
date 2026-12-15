package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	log.SetFlags(0)
	component := flag.String("component", DefaultComponent, "runtime component, e.g. java-runtime-gamma")
	platform := flag.String("platform", DefaultPlatform, "all.json platform key, e.g. mac-os")
	platformLabel := flag.String("platform-label", DefaultPlatformLabel, "output platform label, e.g. macos-x86_64")
	outDir := flag.String("out", "dist/runtime", "output directory for index.json and packages")
	baseURL := flag.String("base-url", "", "base URL written into index.json; defaults to http://<addr> when serving")
	major := flag.Int("major", 0, "override Java major version")
	serve := flag.Bool("serve", false, "serve the output directory over local HTTP after packaging")
	addr := flag.String("addr", "127.0.0.1:8090", "listen address for -serve")
	flag.Parse()

	base := *baseURL
	if base == "" {
		base = "http://" + *addr
	}

	result, err := Package(context.Background(), Options{
		Component:     *component,
		Platform:      *platform,
		PlatformLabel: *platformLabel,
		OutDir:        *outDir,
		BaseURL:       base,
		MajorVersion:  *major,
		Log:           os.Stderr,
	})
	if err != nil {
		log.Fatalf("package runtime: %v", err)
	}
	fmt.Printf("runtime package ready\n")
	fmt.Printf("  component: %s\n", result.Component)
	fmt.Printf("  version:   %s (Java %d)\n", result.Version, result.MajorVersion)
	fmt.Printf("  platform:  %s\n", result.Platform)
	fmt.Printf("  entries:   %d (symlinks %d)\n", result.Entries, result.SymlinkCount)
	fmt.Printf("  archive:   %s (%d bytes)\n", result.TarPath, result.Size)
	fmt.Printf("  sha256:    %s\n", result.SHA256)
	fmt.Printf("  index:     %s\n", result.IndexPath)
	fmt.Printf("  base URL:  %s\n", base)

	if *serve {
		fs := http.FileServer(http.Dir(*outDir))
		log.Printf("serving %s at %s/index.json", *outDir, base)
		if err := http.ListenAndServe(*addr, fs); err != nil {
			log.Fatalf("serve: %v", err)
		}
	}
}
