package source

import (
	"fmt"
	"net/url"
	"strings"
)

// ID is the user-facing download source selection.
type ID string

const (
	Auto     ID = "auto"
	Official ID = "official"
	China    ID = "china"
	Custom   ID = "custom"
)

// Kind describes the resource being downloaded. It is required because the
// same official host/path prefix can represent different BMCLAPI resources.
type Kind string

const (
	KindUnknown    Kind = "unknown"
	KindManifest   Kind = "manifest"
	KindVersion    Kind = "version"
	KindClient     Kind = "client"
	KindAssetIndex Kind = "asset_index"
	KindAsset      Kind = "asset"
	KindLibrary    Kind = "library"
	KindLogging    Kind = "logging"
)

const (
	OfficialManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	ChinaBaseURL        = "https://bmclapi2.bangbang93.com"
)

// Source is one download endpoint.
type Source struct {
	ID          ID
	Label       string
	Type        string // official | mirror | custom
	BaseURL     string
	Builtin     bool
	Attribution string
}

// OfficialSource returns the Mojang source.
func OfficialSource() Source {
	return Source{
		ID:      Official,
		Label:   "官方源",
		Type:    "official",
		BaseURL: "https://piston-meta.mojang.com",
		Builtin: true,
	}
}

// ChinaSource returns the BMCLAPI mirror. Callers must show Attribution in the
// download UI when this source is used.
func ChinaSource() Source {
	return Source{
		ID:          China,
		Label:       "BMCLAPI 国内镜像",
		Type:        "mirror",
		BaseURL:     ChinaBaseURL,
		Builtin:     true,
		Attribution: "BMCLAPI",
	}
}

// Rewrite maps an official URL to this source. It never performs network I/O.
func (s Source) Rewrite(kind Kind, rawURL, versionID string) (string, bool) {
	switch s.ID {
	case Official:
		return rawURL, true
	case China:
		return rewriteChina(kind, rawURL, versionID)
	default:
		return "", false
	}
}

// Resolver is implemented by Snapshot and by future custom sources.
type Resolver interface {
	Resolve(kind Kind, rawURL, versionID string) (string, bool)
}

// CandidateResolver exposes all source candidates, not just the primary.
type CandidateResolver interface {
	Resolver
	Candidates(kind Kind, rawURL, versionID string) []Candidate
}

// Candidate is one source-specific URL for a resource.
type Candidate struct {
	Source Source
	URL    string
}

// Snapshot fixes a source order for one task. Changing settings must not
// change an in-flight task's snapshot.
type Snapshot struct {
	ID        ID
	Primary   Source
	Fallbacks []Source
}

// NewSnapshot builds a source order. Empty ID defaults to auto.
func NewSnapshot(id ID) (Snapshot, error) {
	if id == "" {
		id = Auto
	}
	switch id {
	case Auto:
		return Snapshot{ID: Auto, Primary: ChinaSource(), Fallbacks: []Source{OfficialSource()}}, nil
	case China:
		return Snapshot{ID: China, Primary: ChinaSource()}, nil
	case Official:
		return Snapshot{ID: Official, Primary: OfficialSource()}, nil
	case Custom:
		return Snapshot{}, fmt.Errorf("custom source requires a base URL")
	default:
		return Snapshot{}, fmt.Errorf("unknown download source %q", id)
	}
}

// Sources returns primary followed by fallbacks.
func (s Snapshot) Sources() []Source {
	out := make([]Source, 0, 1+len(s.Fallbacks))
	if s.Primary.ID != "" {
		out = append(out, s.Primary)
	}
	out = append(out, s.Fallbacks...)
	return out
}

// Candidates returns de-duplicated source URLs in snapshot order. Unknown
// official URLs are still returned by the official fallback unchanged.
func (s Snapshot) Candidates(kind Kind, rawURL, versionID string) []Candidate {
	out := make([]Candidate, 0, 1+len(s.Fallbacks))
	seen := map[string]bool{}
	for _, src := range s.Sources() {
		rewritten, ok := src.Rewrite(kind, rawURL, versionID)
		if !ok || rewritten == "" || seen[rewritten] {
			continue
		}
		seen[rewritten] = true
		out = append(out, Candidate{Source: src, URL: rewritten})
	}
	return out
}

// Resolve returns the first candidate, or false when no source can map it.
func (s Snapshot) Resolve(kind Kind, rawURL, versionID string) (string, bool) {
	candidates := s.Candidates(kind, rawURL, versionID)
	if len(candidates) == 0 {
		return "", false
	}
	return candidates[0].URL, true
}

// KindOfURL is a best-effort classifier for callers that only have a URL.
// Asset index and version JSON both use /v1/packages, so callers should pass
// an explicit Kind when that distinction matters.
func KindOfURL(rawURL string) Kind {
	u, err := url.Parse(rawURL)
	if err != nil {
		return KindUnknown
	}
	host := u.Hostname()
	switch {
	case host == "resources.download.minecraft.net":
		return KindAsset
	case host == "libraries.minecraft.net":
		return KindLibrary
	case host == "piston-data.mojang.com":
		if strings.HasSuffix(u.Path, ".xml") {
			return KindLogging
		}
		return KindClient
	case host == "piston-meta.mojang.com" || host == "launchermeta.mojang.com":
		if strings.HasSuffix(u.Path, "version_manifest.json") || strings.HasSuffix(u.Path, "version_manifest_v2.json") {
			return KindManifest
		}
		if strings.Contains(u.Path, "/v1/packages/") {
			return KindVersion
		}
	}
	return KindUnknown
}
