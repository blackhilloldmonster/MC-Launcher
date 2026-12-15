package meta

import (
	"fmt"
	"path/filepath"
	"strings"
)

// EnabledLibraries applies rules, selects the macOS native variant for the
// target architecture, and de-duplicates entries. The key includes the
// classifier so that native-macos and native-macos-arm64 can coexist until the
// architecture filter picks one; this is required by 1.21.x metadata.
func EnabledLibraries(version *VersionDetail, env Environment) ([]ResolvedLibrary, error) {
	if version == nil {
		return nil, fmt.Errorf("nil version")
	}
	out := make([]ResolvedLibrary, 0, len(version.Libraries))
	index := map[string]int{}

	for _, lib := range version.Libraries {
		if !Allowed(lib.Rules, env) {
			continue
		}
		resolved, err := resolveLibrary(lib, env)
		if err != nil {
			return nil, fmt.Errorf("library %s: %w", lib.Name, err)
		}
		if resolved == nil {
			continue
		}
		key := libraryKey(lib.Name, resolved.Classifier)
		if _, ok := index[key]; ok {
			// First-wins: Merge puts child entries before parent entries and
			// within a file the first matching entry is the intended one.
			continue
		}
		index[key] = len(out)
		out = append(out, *resolved)
	}
	return out, nil
}

func resolveLibrary(lib Library, env Environment) (*ResolvedLibrary, error) {
	classifier := nameClassifier(lib.Name)

	// Legacy and 1.16.5-style natives: the "natives" map names the classifier
	// to extract. The base artifact (if any) still belongs on the classpath.
	if lib.Natives != nil {
		nativeClassifier, ok := lib.Natives["osx"]
		if !ok || nativeClassifier == "" {
			return nil, nil
		}
		if lib.Downloads == nil {
			return nil, fmt.Errorf("native library has no downloads")
		}
		native, ok := lib.Downloads.Classifiers[nativeClassifier]
		if !ok {
			return nil, fmt.Errorf("missing classifier %q", nativeClassifier)
		}
		resolved := &ResolvedLibrary{
			Name:           lib.Name,
			NativeArtifact: &native,
			Classifier:     nativeClassifier,
			Native:         true,
			Extract:        lib.Extract,
		}
		if lib.Downloads.Artifact != nil {
			resolved.Artifact = lib.Downloads.Artifact
		}
		return resolved, nil
	}

	// 1.19+ natives are separate entries whose classifier is in the name.
	// Rules often only say "allow osx", so the architecture must be matched
	// here. natives-macos-patch is the x86_64 freetype variant in 1.21.11.
	if classifier != "" && strings.HasPrefix(classifier, "natives-") {
		if !nativeClassifierAllowed(env.Arch, classifier) {
			return nil, nil
		}
		if lib.Downloads == nil || lib.Downloads.Artifact == nil {
			return nil, fmt.Errorf("native library has no artifact")
		}
		return &ResolvedLibrary{
			Name:           lib.Name,
			NativeArtifact: lib.Downloads.Artifact,
			Classifier:     classifier,
			Native:         true,
			Extract:        lib.Extract,
		}, nil
	}

	if lib.Downloads == nil || lib.Downloads.Artifact == nil {
		return nil, nil
	}
	return &ResolvedLibrary{
		Name:       lib.Name,
		Artifact:   lib.Downloads.Artifact,
		Classifier: classifier,
	}, nil
}

func nativeClassifierAllowed(arch, classifier string) bool {
	switch arch {
	case "x86", "x86_64", "amd64":
		return classifier == "natives-macos" ||
			classifier == "natives-macos-patch" ||
			classifier == "natives-osx"
	case "arm64":
		return classifier == "natives-macos-arm64"
	default:
		return false
	}
}

func nameClassifier(name string) string {
	parts := strings.Split(name, ":")
	if len(parts) >= 4 {
		return parts[3]
	}
	return ""
}

func libraryKey(name, classifier string) string {
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return name
	}
	key := parts[0] + ":" + parts[1]
	if len(parts) >= 4 {
		key += ":" + parts[3]
	} else if classifier != "" {
		key += ":" + classifier
	}
	return key
}

// MavenPath derives the repository path for a Maven coordinate.
func MavenPath(name string) (string, error) {
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return "", fmt.Errorf("invalid maven coordinate %q", name)
	}
	classifier := ""
	if len(parts) >= 4 {
		classifier = parts[3]
	}
	return MavenPathWithClassifier(name, classifier)
}

// MavenPathWithClassifier derives the repository path, using an explicit
// classifier when the coordinate does not carry one (the legacy natives map).
func MavenPathWithClassifier(name, classifier string) (string, error) {
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return "", fmt.Errorf("invalid maven coordinate %q", name)
	}
	group, artifact, version := parts[0], parts[1], parts[2]
	if classifier == "" && len(parts) >= 4 {
		classifier = parts[3]
	}
	file := artifact + "-" + version
	if classifier != "" {
		file += "-" + classifier
	}
	file += ".jar"
	return strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + file, nil
}

// ClasspathPath returns the absolute path of the classpath artifact.
func (l ResolvedLibrary) ClasspathPath(librariesDir string) (string, error) {
	return l.downloadPath(librariesDir, l.Artifact)
}

// NativePath returns the absolute path of the native artifact.
func (l ResolvedLibrary) NativePath(librariesDir string) (string, error) {
	return l.downloadPath(librariesDir, l.NativeArtifact)
}

func (l ResolvedLibrary) downloadPath(root string, download *Download) (string, error) {
	if download == nil {
		return "", fmt.Errorf("library %s has no download", l.Name)
	}
	path := download.Path
	if path == "" {
		var err error
		path, err = MavenPathWithClassifier(l.Name, l.Classifier)
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(root, filepath.FromSlash(path)), nil
}

// Classpath joins the client jar and the enabled non-native artifacts.
func Classpath(clientJar, librariesDir string, libraries []ResolvedLibrary) (string, error) {
	if clientJar == "" {
		return "", fmt.Errorf("client jar path is empty")
	}
	parts := []string{clientJar}
	seen := map[string]bool{clientJar: true}
	for _, lib := range libraries {
		if lib.Artifact == nil {
			continue
		}
		path, err := lib.ClasspathPath(librariesDir)
		if err != nil {
			return "", err
		}
		if !seen[path] {
			parts = append(parts, path)
			seen[path] = true
		}
	}
	return strings.Join(parts, ":"), nil
}
