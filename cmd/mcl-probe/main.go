// Command mcl-probe is the M0 command-line prototype: it loads a version JSON
// fixture, resolves rules/libraries, and prints the argv array that the Wails
// layer will later hand to the process supervisor.
package main

import (
	"flag"
	"fmt"
	"os"

	"mc-launcher/internal/identity"
	"mc-launcher/internal/launch"
	"mc-launcher/internal/meta"
)

func main() {
	versionsDir := flag.String("versions", "testdata/versions", "directory containing <version>.json fixtures")
	versionID := flag.String("version", "1.16.5", "version id to resolve")
	osName := flag.String("os", "osx", "rules os.name (osx for macOS)")
	arch := flag.String("arch", "x86", "rules os.arch (x86 for Intel, arm64 for Apple Silicon)")
	osVersion := flag.String("os-version", "12.4", "macOS product version for os.version rules")
	gameDir := flag.String("game", "/tmp/mcl/game", "game directory")
	assetsDir := flag.String("assets", "/tmp/mcl/assets", "assets directory")
	libsDir := flag.String("libs", "/tmp/mcl/libraries", "libraries directory")
	nativesDir := flag.String("natives", "/tmp/mcl/natives", "natives directory")
	clientJar := flag.String("client", "/tmp/mcl/versions/client.jar", "client jar path")
	javaPath := flag.String("java", "/usr/bin/java", "java executable")
	player := flag.String("player", "Steve", "offline player name")
	width := flag.Int("width", 0, "custom resolution width")
	height := flag.Int("height", 0, "custom resolution height")
	fullscreen := flag.Bool("fullscreen", false, "start fullscreen")
	list := flag.Bool("list", false, "list resolved libraries and natives")
	flag.Parse()

	version, err := meta.LoadVersionDir(*versionsDir, *versionID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load version: %v\n", err)
		os.Exit(1)
	}
	env := meta.Environment{
		OS:        *osName,
		Arch:      *arch,
		OSVersion: *osVersion,
		Features:  map[string]bool{},
	}
	libraries, err := meta.EnabledLibraries(version, env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve libraries: %v\n", err)
		os.Exit(1)
	}
	uuid, err := identity.UUIDNoDashes(*player)
	if err != nil {
		fmt.Fprintf(os.Stderr, "player: %v\n", err)
		os.Exit(1)
	}

	argv, err := launch.Build(launch.Options{
		Version:          version,
		Libraries:        libraries,
		Environment:      env,
		JavaPath:         *javaPath,
		GameDir:          *gameDir,
		AssetsDir:        *assetsDir,
		LibrariesDir:     *libsDir,
		ClientJar:        *clientJar,
		NativesDir:       *nativesDir,
		PlayerName:       *player,
		UUID:             uuid,
		ResolutionWidth:  *width,
		ResolutionHeight: *height,
		Fullscreen:       *fullscreen,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "build command: %v\n", err)
		os.Exit(1)
	}

	javaMajor := 0
	if version.JavaVersion != nil {
		javaMajor = version.JavaVersion.MajorVersion
	}
	fmt.Printf("version=%s type=%s java=%d libs=%d natives=%d\n",
		version.ID, version.Type, javaMajor, len(libraries), countNatives(libraries))

	if *list {
		classpath, err := meta.Classpath(*clientJar, *libsDir, libraries)
		if err != nil {
			fmt.Fprintf(os.Stderr, "classpath: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("classpath:")
		for _, entry := range splitOnColon(classpath) {
			fmt.Printf("  %s\n", entry)
		}
		fmt.Println("natives:")
		for _, lib := range libraries {
			if !lib.Native {
				continue
			}
			path, err := lib.NativePath(*libsDir)
			if err != nil {
				fmt.Printf("  %s: %v\n", lib.Name, err)
				continue
			}
			fmt.Printf("  [%s] %s\n", lib.Classifier, path)
		}
	}

	fmt.Println("argv:")
	for i, arg := range argv {
		fmt.Printf("%3d  %s\n", i, arg)
	}
}

func countNatives(libraries []meta.ResolvedLibrary) int {
	n := 0
	for _, lib := range libraries {
		if lib.Native {
			n++
		}
	}
	return n
}

func splitOnColon(value string) []string {
	var out []string
	current := ""
	for _, r := range value {
		if r == ':' {
			out = append(out, current)
			current = ""
			continue
		}
		current += string(r)
	}
	if current != "" {
		out = append(out, current)
	}
	return out
}
