package runtime

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mc-launcher/internal/download"
	sourcepkg "mc-launcher/internal/source"
)

// Resolved is the selected Java executable and its provenance.
type Resolved struct {
	Path      string
	Source    string
	Component string
	Version   string
	Major     int
	Arch      string
}

// ResolveOptions controls the three-level fallback:
// local managed runtime -> user-configured OSS -> system Java.
type ResolveOptions struct {
	Component       string
	Major           int
	Platform        string
	RuntimesRoot    string
	OSSBaseURL      string
	Snapshot        sourcepkg.Snapshot
	Client          *http.Client
	Downloader      *download.Downloader
	SystemJavaPaths []string
}

// Resolve tries local, OSS, then system Java. It never silently downgrades a
// required major version.
func Resolve(ctx context.Context, opts ResolveOptions) (*Resolved, error) {
	platform := opts.Platform
	if platform == "" {
		platform = "macos-x86_64"
	}
	javaBin := "jre.bundle/Contents/Home/bin/java"
	if opts.RuntimesRoot != "" && opts.Component != "" {
		local := LocalJavaPath(opts.RuntimesRoot, opts.Component, platform, javaBin)
		if IsExecutable(local) {
			return &Resolved{Path: local, Source: "managed", Component: opts.Component, Major: opts.Major}, nil
		}
	}

	var attempted []string
	if opts.OSSBaseURL != "" && opts.Component != "" && opts.RuntimesRoot != "" {
		attempted = append(attempted, "oss:"+opts.Component)
		idx, err := FetchIndex(ctx, opts.Client, opts.OSSBaseURL, filepath.Join(opts.RuntimesRoot, "index.json"), time.Hour)
		if err == nil {
			if rt, ok := Find(idx, opts.Component, platform); ok {
				if opts.Major == 0 || rt.MajorVersion == 0 || rt.MajorVersion == opts.Major {
					path, installErr := Install(ctx, InstallOptions{
						Runtime:    rt,
						Root:       opts.RuntimesRoot,
						Downloader: opts.Downloader,
					})
					if installErr == nil {
						return &Resolved{
							Path:      filepath.Join(path, filepath.FromSlash(rt.JavaBin)),
							Source:    "oss",
							Component: rt.Component,
							Version:   rt.Version,
							Major:     rt.MajorVersion,
						}, nil
					}
				}
			}
		}
	}

	if opts.Snapshot.ID != "" && opts.RuntimesRoot != "" && opts.Component != "" {
		if src, ok := FindFor(opts.Component, platform, opts.Major); ok {
			attempted = append(attempted, "catalog:"+src.ID)
			path, installErr := InstallSourceWithSnapshot(ctx, src, opts.RuntimesRoot, opts.Downloader, opts.Snapshot)
			if installErr == nil {
				return &Resolved{
					Path:      filepath.Join(path, filepath.FromSlash(javaBin)),
					Source:    "catalog",
					Component: src.Component,
					Version:   src.Version,
					Major:     src.Major,
				}, nil
			}
		}
	}

	attempted = append(attempted, "system")
	for _, candidate := range systemJavaCandidates(opts.SystemJavaPaths) {
		info, err := DetectJava(ctx, candidate)
		if err != nil {
			continue
		}
		if opts.Major != 0 && info.Major != opts.Major {
			continue
		}
		return &Resolved{
			Path:    info.Path,
			Source:  "system",
			Version: info.Version,
			Major:   info.Major,
			Arch:    info.Arch,
		}, nil
	}
	return nil, fmt.Errorf("no Java runtime for %s (major %d); tried %s", opts.Component, opts.Major, strings.Join(attempted, ", "))
}

// JavaInfo is the result of probing a java executable.
type JavaInfo struct {
	Path    string
	Version string
	Major   int
	Arch    string
}

var versionPattern = regexp.MustCompile(`version "([0-9]+)(?:\.([0-9]+))?`)

// DetectJava runs `java -version` and parses the version; it also tries
// -XshowSettings:properties for os.arch. macOS /usr/bin/java stub failures are
// returned as errors, so callers do not treat the stub as a runtime.
func DetectJava(ctx context.Context, path string) (JavaInfo, error) {
	if path == "" {
		return JavaInfo{}, fmt.Errorf("empty java path")
	}
	out, err := exec.CommandContext(ctx, path, "-version").CombinedOutput()
	text := string(out)
	if err != nil {
		return JavaInfo{}, fmt.Errorf("java -version: %w (%s)", err, strings.TrimSpace(text))
	}
	m := versionPattern.FindStringSubmatch(text)
	if len(m) < 2 {
		return JavaInfo{}, fmt.Errorf("cannot parse java version from %q", strings.TrimSpace(text))
	}
	major, _ := strconv.Atoi(m[1])
	if m[1] == "1" && len(m) > 2 && m[2] != "" {
		major, _ = strconv.Atoi(m[2])
	}
	arch := ""
	props, _ := exec.CommandContext(ctx, path, "-XshowSettings:properties", "-version").CombinedOutput()
	for _, line := range strings.Split(string(props), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "os.arch =") {
			arch = strings.TrimSpace(strings.TrimPrefix(line, "os.arch ="))
			break
		}
	}
	return JavaInfo{Path: path, Version: m[1] + "." + m[2], Major: major, Arch: arch}, nil
}

func systemJavaCandidates(explicit []string) []string {
	var candidates []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		candidates = append(candidates, path)
	}
	for _, path := range explicit {
		add(path)
	}
	home, _ := os.UserHomeDir()
	for _, pattern := range []string{
		"/Library/Java/JavaVirtualMachines/*/Contents/Home/bin/java",
		filepath.Join(home, "Library/Java/JavaVirtualMachines/*/Contents/Home/bin/java"),
	} {
		matches, _ := filepath.Glob(pattern)
		for _, path := range matches {
			add(path)
		}
	}
	if path, err := exec.LookPath("java"); err == nil {
		add(path)
	}
	return candidates
}
