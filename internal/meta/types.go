// Package meta reads and merges Minecraft version metadata. It intentionally
// has no dependency on Wails so it can be tested on its own.
package meta

import (
	"encoding/json"
	"fmt"
	"time"
)

// Manifest is the version_manifest_v2.json document.
type Manifest struct {
	Latest   Latest           `json:"latest"`
	Versions []VersionSummary `json:"versions"`
}

// Latest points at the current release and snapshot.
type Latest struct {
	Release  string `json:"release"`
	Snapshot string `json:"snapshot"`
}

// VersionSummary is one entry in the version manifest.
type VersionSummary struct {
	ID              string    `json:"id"`
	Type            string    `json:"type"`
	URL             string    `json:"url"`
	Time            time.Time `json:"time"`
	ReleaseTime     time.Time `json:"releaseTime"`
	SHA1            string    `json:"sha1"`
	ComplianceLevel int       `json:"complianceLevel"`
}

// VersionDetail is a single version JSON after inheritance merging.
type VersionDetail struct {
	ID                     string            `json:"id"`
	Type                   string            `json:"type"`
	MainClass              string            `json:"mainClass"`
	Assets                 string            `json:"assets"`
	AssetIndex             *AssetIndex       `json:"assetIndex,omitempty"`
	Downloads              *VersionDownloads `json:"downloads,omitempty"`
	JavaVersion            *JavaVersion      `json:"javaVersion,omitempty"`
	Libraries              []Library         `json:"libraries,omitempty"`
	Arguments              *Arguments        `json:"arguments,omitempty"`
	MinecraftArguments     string            `json:"minecraftArguments,omitempty"`
	Logging                *Logging          `json:"logging,omitempty"`
	InheritsFrom           string            `json:"inheritsFrom,omitempty"`
	ReleaseTime            time.Time         `json:"releaseTime,omitempty"`
	Time                   time.Time         `json:"time,omitempty"`
	MinimumLauncherVersion int               `json:"minimumLauncherVersion,omitempty"`
}

// AssetIndex describes the asset index used by a version.
type AssetIndex struct {
	ID        string `json:"id"`
	SHA1      string `json:"sha1"`
	Size      int64  `json:"size"`
	TotalSize int64  `json:"totalSize"`
	URL       string `json:"url"`
}

// VersionDownloads contains the client and server jars.
type VersionDownloads struct {
	Client Download `json:"client"`
	Server Download `json:"server"`
}

// Download describes one downloadable file. Path is used by libraries.
type Download struct {
	Path string `json:"path,omitempty"`
	SHA1 string `json:"sha1"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// JavaVersion is the runtime requirement declared by a version.
type JavaVersion struct {
	Component    string `json:"component"`
	MajorVersion int    `json:"majorVersion"`
}

// Library is one entry of the libraries array.
type Library struct {
	Name      string            `json:"name"`
	Downloads *LibraryDownloads `json:"downloads,omitempty"`
	Natives   map[string]string `json:"natives,omitempty"`
	Rules     []Rule            `json:"rules,omitempty"`
	Extract   *Extract          `json:"extract,omitempty"`
}

// LibraryDownloads contains the main artifact and native classifiers.
type LibraryDownloads struct {
	Artifact    *Download           `json:"artifact,omitempty"`
	Classifiers map[string]Download `json:"classifiers,omitempty"`
}

// Extract controls which entries are skipped when unpacking a native jar.
type Extract struct {
	Exclude []string `json:"exclude,omitempty"`
}

// Arguments is the modern argument array format.
type Arguments struct {
	Game []Argument `json:"game,omitempty"`
	JVM  []Argument `json:"jvm,omitempty"`
}

// HasMissingArgumentValues reports whether the document contains argument
// entries without values. Such a document is normally a cache written by an
// older launcher build that dropped Argument.Values during JSON marshaling.
func (v *VersionDetail) HasMissingArgumentValues() bool {
	if v == nil || v.Arguments == nil {
		return false
	}
	for _, list := range [][]Argument{v.Arguments.Game, v.Arguments.JVM} {
		for _, argument := range list {
			if len(argument.Values) == 0 {
				return true
			}
		}
	}
	return false
}

// Argument is a string or string array with optional rules. Values is
// normalized to a slice by UnmarshalJSON.
type Argument struct {
	Rules  []Rule   `json:"rules,omitempty"`
	Values []string `json:"-"`
}

// MarshalJSON preserves the original "value" shape when a version JSON is
// cached or re-serialized. Without this, Values (json:"-") would be dropped
// and a cached version would lose every JVM/game argument.
func (a Argument) MarshalJSON() ([]byte, error) {
	if len(a.Values) == 0 {
		return json.Marshal(struct {
			Rules []Rule `json:"rules,omitempty"`
		}{a.Rules})
	}
	if len(a.Values) == 1 {
		return json.Marshal(struct {
			Rules []Rule `json:"rules,omitempty"`
			Value string `json:"value"`
		}{a.Rules, a.Values[0]})
	}
	return json.Marshal(struct {
		Rules []Rule   `json:"rules,omitempty"`
		Value []string `json:"value"`
	}{a.Rules, a.Values})
}

// UnmarshalJSON accepts both "value": "x" and "value": ["x", "y"].
func (a *Argument) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.Values = []string{value}
		return nil
	}
	var raw struct {
		Rules []Rule          `json:"rules"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Rules = raw.Rules
	if len(raw.Value) == 0 || string(raw.Value) == "null" {
		return nil
	}
	if raw.Value[0] == '[' {
		return json.Unmarshal(raw.Value, &a.Values)
	}
	var value string
	if err := json.Unmarshal(raw.Value, &value); err != nil {
		return err
	}
	a.Values = []string{value}
	return nil
}

// Rule decides whether a library or argument applies on the current platform.
type Rule struct {
	Action   string          `json:"action"`
	OS       *OSRule         `json:"os,omitempty"`
	Features map[string]bool `json:"features,omitempty"`
}

// OSRule is the operating-system condition of a rule.
type OSRule struct {
	Name    string `json:"name,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Version string `json:"version,omitempty"`
}

// Logging describes the log4j configuration shipped with a version.
type Logging struct {
	Client *LoggingClient `json:"client,omitempty"`
}

// LoggingClient is the client-side logging configuration.
type LoggingClient struct {
	Argument string   `json:"argument"`
	File     Download `json:"file"`
	Type     string   `json:"type"`
}

// ResolvedLibrary is a library after rules filtering, native selection, and
// de-duplication.
type ResolvedLibrary struct {
	Name           string
	Artifact       *Download
	NativeArtifact *Download
	Classifier     string
	Native         bool
	Extract        *Extract
}

// String is useful in tests and diagnostics.
func (l ResolvedLibrary) String() string {
	if l.Native {
		return fmt.Sprintf("%s (native %s)", l.Name, l.Classifier)
	}
	return l.Name
}
