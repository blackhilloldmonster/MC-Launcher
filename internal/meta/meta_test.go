package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadFixture(t *testing.T, id string) *VersionDetail {
	t.Helper()
	version, err := LoadVersionDir("../../testdata/versions", id)
	if err != nil {
		t.Fatalf("load %s: %v", id, err)
	}
	return version
}

func testEnv(arch string) Environment {
	return Environment{
		OS:        "osx",
		Arch:      arch,
		OSVersion: "12.4",
		Features:  map[string]bool{},
	}
}

func findLibrary(libraries []ResolvedLibrary, name string) *ResolvedLibrary {
	for i := range libraries {
		if libraries[i].Name == name {
			return &libraries[i]
		}
	}
	return nil
}

func TestEnabledLibraries1165(t *testing.T) {
	version := loadFixture(t, "1.16.5")
	libraries, err := EnabledLibraries(version, testEnv("x86"))
	if err != nil {
		t.Fatal(err)
	}

	var lwjgl *ResolvedLibrary
	for i := range libraries {
		if libraries[i].Name == "org.lwjgl:lwjgl:3.2.1" && libraries[i].Native {
			lwjgl = &libraries[i]
			break
		}
	}
	if lwjgl == nil {
		t.Fatal("lwjgl 3.2.1 native entry was not enabled on macOS")
	}
	if lwjgl.Artifact == nil || !strings.Contains(lwjgl.Artifact.Path, "lwjgl-3.2.1.jar") {
		t.Fatalf("lwjgl 3.2.1 classpath artifact missing: %+v", lwjgl.Artifact)
	}
	if lwjgl.NativeArtifact == nil || !strings.Contains(lwjgl.NativeArtifact.Path, "natives-macos") {
		t.Fatalf("lwjgl 3.2.1 native artifact missing: %+v", lwjgl.NativeArtifact)
	}
	if !lwjgl.Native || lwjgl.Classifier != "natives-macos" {
		t.Fatalf("unexpected native selection: %+v", lwjgl)
	}
	if findLibrary(libraries, "org.lwjgl:lwjgl:3.2.2") != nil {
		t.Fatal("lwjgl 3.2.2 must be disallowed on macOS")
	}
}

func TestEnabledLibraries1211Arch(t *testing.T) {
	version := loadFixture(t, "1.21.11")

	intel, err := EnabledLibraries(version, testEnv("x86"))
	if err != nil {
		t.Fatal(err)
	}
	if findLibrary(intel, "org.lwjgl:lwjgl:3.3.3:natives-macos") == nil {
		t.Fatal("Intel build is missing natives-macos")
	}
	if findLibrary(intel, "org.lwjgl:lwjgl:3.3.3:natives-macos-arm64") != nil {
		t.Fatal("Intel build must not include natives-macos-arm64")
	}
	if findLibrary(intel, "org.lwjgl:lwjgl-freetype:3.3.3:natives-macos-patch") == nil {
		t.Fatal("Intel build is missing the freetype natives-macos-patch variant")
	}
	base := findLibrary(intel, "org.lwjgl:lwjgl:3.3.3")
	if base == nil || base.Artifact == nil {
		t.Fatal("lwjgl base artifact must remain on the classpath")
	}

	arm, err := EnabledLibraries(version, testEnv("arm64"))
	if err != nil {
		t.Fatal(err)
	}
	if findLibrary(arm, "org.lwjgl:lwjgl:3.3.3:natives-macos-arm64") == nil {
		t.Fatal("arm64 build is missing natives-macos-arm64")
	}
	if findLibrary(arm, "org.lwjgl:lwjgl:3.3.3:natives-macos") != nil {
		t.Fatal("arm64 build must not include natives-macos")
	}
	if findLibrary(arm, "org.lwjgl:lwjgl-freetype:3.3.3:natives-macos-patch") != nil {
		t.Fatal("arm64 build must not include the x86_64 freetype patch")
	}
}

func TestEnabledLibraries1122(t *testing.T) {
	version := loadFixture(t, "1.12.2")
	libraries, err := EnabledLibraries(version, testEnv("x86"))
	if err != nil {
		t.Fatal(err)
	}
	// 1.12.2 lists 2.9.4 first but disallows osx; the macOS variant is the
	// native-only 2.9.2 entry.
	if findLibrary(libraries, "org.lwjgl.lwjgl:lwjgl-platform:2.9.4-nightly-20150209") != nil {
		t.Fatal("lwjgl-platform 2.9.4 must be disallowed on macOS")
	}
	platform := findLibrary(libraries, "org.lwjgl.lwjgl:lwjgl-platform:2.9.2-nightly-20140822")
	if platform == nil {
		t.Fatal("lwjgl-platform 2.9.2 was not enabled")
	}
	if platform.Artifact != nil {
		t.Fatal("the 2.9.2 lwjgl-platform entry is native-only")
	}
	if platform.NativeArtifact == nil || platform.Classifier != "natives-osx" {
		t.Fatalf("lwjgl-platform native classifier missing: %+v", platform)
	}
}

func TestRulesFeatures(t *testing.T) {
	env := testEnv("x86")
	env.Features["has_custom_resolution"] = true
	rule := Rule{Action: "allow", Features: map[string]bool{"has_custom_resolution": true}}
	if !Allowed([]Rule{rule}, env) {
		t.Fatal("feature rule should match")
	}
	if Allowed([]Rule{rule}, testEnv("x86")) {
		t.Fatal("feature rule should not match when the feature is false")
	}

	osx := Rule{Action: "allow", OS: &OSRule{Name: "osx"}}
	windows := Rule{Action: "allow", OS: &OSRule{Name: "windows"}}
	if !Allowed([]Rule{osx}, env) || Allowed([]Rule{windows}, env) {
		t.Fatal("os.name rule mismatch")
	}
	arch := Rule{Action: "allow", OS: &OSRule{Arch: "x86"}}
	if !Allowed([]Rule{arch}, env) {
		t.Fatal("os.arch x86 should match Intel")
	}
	version := Rule{Action: "allow", OS: &OSRule{Name: "osx", Version: "^12\\."}}
	if !Allowed([]Rule{version}, env) {
		t.Fatal("os.version 12.x should match")
	}
}

func TestMergeInheritance(t *testing.T) {
	parent := &VersionDetail{
		ID:        "parent",
		Type:      "release",
		MainClass: "parent.Main",
		Assets:    "parent-assets",
		Libraries: []Library{{Name: "g:a:1"}},
		Arguments: &Arguments{
			Game: []Argument{{Values: []string{"--parent"}}},
			JVM:  []Argument{{Values: []string{"-Dparent=1"}}},
		},
	}
	child := &VersionDetail{
		ID:           "child",
		InheritsFrom: "parent",
		Libraries:    []Library{{Name: "g:b:1"}},
		Arguments: &Arguments{
			Game: []Argument{{Values: []string{"--child"}}},
		},
	}
	merged := Merge(parent, child)
	if merged.ID != "child" || merged.MainClass != "parent.Main" || merged.Assets != "parent-assets" {
		t.Fatalf("scalar merge failed: %+v", merged)
	}
	if len(merged.Libraries) != 2 {
		t.Fatalf("libraries not appended: %+v", merged.Libraries)
	}
	if len(merged.Arguments.Game) != 2 || len(merged.Arguments.JVM) != 1 {
		t.Fatalf("arguments not appended: %+v", merged.Arguments)
	}
	if merged.InheritsFrom != "" {
		t.Fatal("InheritsFrom should be cleared after merge")
	}
}

func TestResolveCycle(t *testing.T) {
	versions := map[string]*VersionDetail{
		"a": {ID: "a", InheritsFrom: "b"},
		"b": {ID: "b", InheritsFrom: "a"},
	}
	_, err := Resolve("a", func(id string) (*VersionDetail, error) {
		return versions[id], nil
	})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestMavenPath(t *testing.T) {
	got, err := MavenPath("org.lwjgl:lwjgl:3.3.3")
	if err != nil {
		t.Fatal(err)
	}
	if got != "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar" {
		t.Fatalf("unexpected maven path: %s", got)
	}
	got, err = MavenPath("org.lwjgl:lwjgl:3.3.3:natives-macos")
	if err != nil {
		t.Fatal(err)
	}
	if got != "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-macos.jar" {
		t.Fatalf("unexpected native maven path: %s", got)
	}
}

func TestArgumentJSONRoundTrip(t *testing.T) {
	input := []byte(`{
		"id": "1.21.11",
		"mainClass": "net.minecraft.client.main.Main",
		"arguments": {
			"jvm": [
				{"rules": [{"action": "allow", "os": {"name": "osx"}}], "value": ["-XstartOnFirstThread"]},
				"-Djava.library.path=${natives_directory}"
			],
			"game": [
				"--username",
				{"rules": [{"action": "allow", "features": {"has_custom_resolution": true}}], "value": ["--width", "${resolution_width}"]}
			]
		}
	}`)
	var version VersionDetail
	if err := json.Unmarshal(input, &version); err != nil {
		t.Fatal(err)
	}
	if version.HasMissingArgumentValues() {
		t.Fatal("complete metadata was reported as missing argument values")
	}

	encoded, err := json.Marshal(&version)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"-XstartOnFirstThread"`) {
		t.Fatalf("JVM argument was dropped during marshal: %s", encoded)
	}
	var round VersionDetail
	if err := json.Unmarshal(encoded, &round); err != nil {
		t.Fatal(err)
	}
	if round.HasMissingArgumentValues() {
		t.Fatalf("round-tripped metadata lost values: %s", encoded)
	}
	if len(round.Arguments.JVM) != 2 || len(round.Arguments.Game) != 2 {
		t.Fatalf("unexpected round-trip arguments: %+v", round.Arguments)
	}
	if len(round.Arguments.JVM[0].Values) != 1 || round.Arguments.JVM[0].Values[0] != "-XstartOnFirstThread" {
		t.Fatalf("JVM value mismatch: %+v", round.Arguments.JVM[0])
	}
}

func TestHasMissingArgumentValues(t *testing.T) {
	version := &VersionDetail{
		Arguments: &Arguments{
			JVM: []Argument{{Rules: []Rule{{Action: "allow", OS: &OSRule{Name: "osx"}}}}},
		},
	}
	if !version.HasMissingArgumentValues() {
		t.Fatal("rule-only argument should be detected as incomplete")
	}
	version.Arguments.JVM[0].Values = []string{"-XstartOnFirstThread"}
	if version.HasMissingArgumentValues() {
		t.Fatal("complete argument should not be detected as incomplete")
	}
}

func TestFetchVersionRepairsCachedArguments(t *testing.T) {
	const complete = `{
		"id": "1.21.11",
		"mainClass": "net.minecraft.client.main.Main",
		"arguments": {
			"jvm": [
				{"rules": [{"action": "allow", "os": {"name": "osx"}}], "value": ["-XstartOnFirstThread"]}
			]
		}
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(complete))
	}))
	defer server.Close()

	cachePath := filepath.Join(t.TempDir(), "1.21.11.json")
	corrupt := `{"id":"1.21.11","mainClass":"net.minecraft.client.main.Main","arguments":{"jvm":[{"rules":[{"action":"allow","os":{"name":"osx"}}]}]}}`
	if err := os.WriteFile(cachePath, []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}

	version, err := FetchVersion(context.Background(), server.Client(), server.URL, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if version.HasMissingArgumentValues() {
		t.Fatal("FetchVersion returned a cached version with missing arguments")
	}
	cached, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cached), `"-XstartOnFirstThread"`) {
		t.Fatalf("repaired cache still lacks the JVM argument: %s", cached)
	}
}
