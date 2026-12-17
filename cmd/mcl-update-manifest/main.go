// Command mcl-update-manifest builds a Wails endpoint update manifest
// (latest.json) from one or more release ZIPs. The ZIPs and manifest must be
// published on the same CDN origin; the manifest carries SHA-256 digests.
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type manifest struct {
	SchemaVersion int        `json:"schemaVersion"`
	Version       string     `json:"version"`
	Channel       string     `json:"channel"`
	Name          string     `json:"name"`
	PublishedAt   string     `json:"publishedAt"`
	Artifacts     []artifact `json:"artifacts"`
}

type artifact struct {
	URL        string `json:"url"`
	Filename   string `json:"filename"`
	Filetype   string `json:"filetype"`
	Size       int64  `json:"size"`
	Platform   string `json:"platform"`
	Arch       string `json:"arch"`
	DigestAlgo string `json:"digestAlgo"`
	Digest     string `json:"digest"`
}

func main() {
	version := flag.String("version", "", "release version without leading v")
	baseURL := flag.String("base-url", "", "CDN base URL containing the ZIPs")
	out := flag.String("out", "latest.json", "output manifest path")
	channel := flag.String("channel", "stable", "release channel")
	flag.Parse()
	m, err := buildManifest(*version, *baseURL, *channel, flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d artifacts, version %s)\n", *out, len(m.Artifacts), m.Version)
}

func buildManifest(version, baseURL, channel string, zipPaths []string) (*manifest, error) {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		return nil, fmt.Errorf("version is required")
	}
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("base-url must be an absolute URL")
	}
	if len(zipPaths) == 0 {
		return nil, fmt.Errorf("at least one ZIP path is required")
	}
	if channel == "" {
		channel = "stable"
	}
	m := &manifest{
		SchemaVersion: 1, Version: version, Channel: channel,
		Name: "MC-Launcher " + version, PublishedAt: time.Now().UTC().Format(time.RFC3339),
	}
	seenArch := map[string]bool{}
	for _, zipPath := range zipPaths {
		filename := filepath.Base(zipPath)
		arch, err := archFromFilename(filename)
		if err != nil {
			return nil, err
		}
		if seenArch[arch] {
			return nil, fmt.Errorf("duplicate architecture %s", arch)
		}
		seenArch[arch] = true
		info, err := os.Stat(zipPath)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", zipPath)
		}
		digest, err := sha256File(zipPath)
		if err != nil {
			return nil, err
		}
		m.Artifacts = append(m.Artifacts, artifact{
			URL:        strings.TrimRight(base.String(), "/") + "/" + path.Base(filename),
			Filename:   filename,
			Filetype:   "zip",
			Size:       info.Size(),
			Platform:   "darwin",
			Arch:       arch,
			DigestAlgo: "sha256",
			Digest:     base64.StdEncoding.EncodeToString(digest),
		})
	}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Arch < m.Artifacts[j].Arch })
	return m, nil
}

func archFromFilename(filename string) (string, error) {
	lower := strings.ToLower(filename)
	switch {
	case strings.Contains(lower, "arm64"), strings.Contains(lower, "aarch64"):
		return "arm64", nil
	case strings.Contains(lower, "amd64"), strings.Contains(lower, "x86_64"), strings.Contains(lower, "x64"):
		return "amd64", nil
	default:
		return "", fmt.Errorf("cannot determine architecture from %s", filename)
	}
}

func sha256File(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}
