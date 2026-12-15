package launch

import (
	"strings"
	"testing"

	"mc-launcher/internal/identity"
	"mc-launcher/internal/meta"
)

func buildFor(t *testing.T, id string) []string {
	t.Helper()
	version, err := meta.LoadVersionDir("../../testdata/versions", id)
	if err != nil {
		t.Fatalf("load %s: %v", id, err)
	}
	env := meta.Environment{OS: "osx", Arch: "x86", OSVersion: "12.4", Features: map[string]bool{}}
	libraries, err := meta.EnabledLibraries(version, env)
	if err != nil {
		t.Fatalf("libraries %s: %v", id, err)
	}
	uuid, err := identity.UUIDNoDashes("Steve")
	if err != nil {
		t.Fatal(err)
	}
	argv, err := Build(Options{
		Version:      version,
		Libraries:    libraries,
		Environment:  env,
		JavaPath:     "/usr/bin/java",
		GameDir:      "/tmp/mcl/game",
		AssetsDir:    "/tmp/mcl/assets",
		LibrariesDir: "/tmp/mcl/libraries",
		ClientJar:    "/tmp/mcl/versions/client.jar",
		NativesDir:   "/tmp/mcl/natives",
		PlayerName:   "Steve",
		UUID:         uuid,
	})
	if err != nil {
		t.Fatalf("build %s: %v", id, err)
	}
	return argv
}

func assertNoPlaceholders(t *testing.T, argv []string) {
	t.Helper()
	for _, arg := range argv {
		if strings.Contains(arg, "${") {
			t.Fatalf("unresolved placeholder: %q", arg)
		}
	}
}

func indexOf(argv []string, want string) int {
	for i, arg := range argv {
		if arg == want {
			return i
		}
	}
	return -1
}

func TestModern1165(t *testing.T) {
	argv := buildFor(t, "1.16.5")
	assertNoPlaceholders(t, argv)

	cp := indexOf(argv, "-cp")
	if cp < 0 || cp+1 >= len(argv) {
		t.Fatal("-cp is missing")
	}
	classpath := argv[cp+1]
	if !strings.Contains(classpath, "lwjgl-3.2.1.jar") {
		t.Fatalf("classpath is missing lwjgl 3.2.1: %s", classpath)
	}
	if strings.Contains(classpath, "lwjgl-3.2.2.jar") {
		t.Fatalf("classpath contains disallowed lwjgl 3.2.2: %s", classpath)
	}
	if !containsPrefix(argv, "-Djava.library.path=/tmp/mcl/natives") {
		t.Fatal("java.library.path is missing")
	}
	if indexOf(argv, "net.minecraft.client.main.Main") < 0 {
		t.Fatal("main class is missing")
	}
	if indexOf(argv, "--username") < 0 || argv[indexOf(argv, "--username")+1] != "Steve" {
		t.Fatal("username argument is missing")
	}
	uuid := indexOf(argv, "--uuid")
	if uuid < 0 || strings.Contains(argv[uuid+1], "-") {
		t.Fatal("uuid must be present without hyphens")
	}
}

func TestModern1211(t *testing.T) {
	argv := buildFor(t, "1.21.11")
	assertNoPlaceholders(t, argv)
	if indexOf(argv, "-XstartOnFirstThread") < 0 {
		t.Fatal("1.21.11 must get -XstartOnFirstThread from its own JSON")
	}
	cp := indexOf(argv, "-cp")
	if cp < 0 || cp+1 >= len(argv) {
		t.Fatal("-cp is missing")
	}
	if strings.Contains(argv[cp+1], "natives-macos") {
		t.Fatalf("native jars must not be on the classpath: %s", argv[cp+1])
	}
	if indexOf(argv, "--clientId") < 0 {
		t.Fatal("clientId argument is missing")
	}
}

func TestLegacy1122(t *testing.T) {
	argv := buildFor(t, "1.12.2")
	assertNoPlaceholders(t, argv)
	if !containsPrefix(argv, "-Djava.library.path=/tmp/mcl/natives") {
		t.Fatal("legacy launch is missing java.library.path")
	}
	if indexOf(argv, "-cp") < 0 {
		t.Fatal("legacy launch is missing -cp")
	}
	if indexOf(argv, "--assetsDir") < 0 || indexOf(argv, "--assetIndex") < 0 {
		t.Fatal("legacy launch is missing assets arguments")
	}
	if indexOf(argv, "net.minecraft.client.main.Main") < 0 {
		t.Fatal("legacy main class is missing")
	}
}

func containsPrefix(argv []string, prefix string) bool {
	for _, arg := range argv {
		if strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func TestSplitArgsQuotes(t *testing.T) {
	args, err := splitArgs(`--gameDir "/tmp/my game" --username Steve`)
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 4 || args[1] != "/tmp/my game" {
		t.Fatalf("unexpected split: %#v", args)
	}
}

func TestBuildAddsMissingRequiredGameOptions(t *testing.T) {
	version := &meta.VersionDetail{
		ID:        "test",
		MainClass: "net.minecraft.client.main.Main",
		Assets:    "legacy",
		Arguments: &meta.Arguments{Game: []meta.Argument{{Values: []string{"--username", "${auth_player_name}"}}}},
	}
	argv, err := Build(Options{
		Version:      version,
		Environment:  meta.Environment{OS: "osx", Arch: "x86"},
		JavaPath:     "/usr/bin/java",
		GameDir:      "/tmp/game",
		AssetsDir:    "/tmp/assets",
		LibrariesDir: "/tmp/libs",
		ClientJar:    "/tmp/client.jar",
		NativesDir:   "/tmp/natives",
		PlayerName:   "Steve",
		UUID:         "5627dd98e6be3c21b8a8e92344183641",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--accessToken", "--version", "--gameDir", "--assetsDir", "--assetIndex", "--uuid", "--userType"} {
		if !hasArg(argv, flag) {
			t.Fatalf("missing %s in %#v", flag, argv)
		}
	}
}

func TestBuildAddsStartOnFirstThreadForMacOS(t *testing.T) {
	version := &meta.VersionDetail{
		ID:        "test",
		MainClass: "net.minecraft.client.main.Main",
		Assets:    "legacy",
		Arguments: &meta.Arguments{Game: []meta.Argument{{Values: []string{"--username", "${auth_player_name}"}}}},
	}
	argv, err := Build(Options{
		Version:      version,
		Environment:  meta.Environment{OS: "osx", Arch: "arm64"},
		JavaPath:     "/usr/bin/java",
		GameDir:      "/tmp/game",
		AssetsDir:    "/tmp/assets",
		LibrariesDir: "/tmp/libs",
		ClientJar:    "/tmp/client.jar",
		NativesDir:   "/tmp/natives",
		PlayerName:   "Steve",
		UUID:         "5627dd98e6be3c21b8a8e92344183641",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasArg(argv, "-XstartOnFirstThread") {
		t.Fatalf("missing -XstartOnFirstThread in %#v", argv)
	}
	if hasArg(argv, "-XstartOnFirstThread") && indexOf(argv, "-XstartOnFirstThread") > indexOf(argv, "net.minecraft.client.main.Main") {
		t.Fatal("-XstartOnFirstThread must precede the main class")
	}
}
