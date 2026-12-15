// Package launch builds the Java argv array for modern and legacy versions.
package launch

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"mc-launcher/internal/meta"
	"mc-launcher/internal/version"
)

// Options is the fully resolved input for one launch.
type Options struct {
	Version     *meta.VersionDetail
	Libraries   []meta.ResolvedLibrary
	Environment meta.Environment

	JavaPath     string
	GameDir      string
	AssetsDir    string
	LibrariesDir string
	ClientJar    string
	NativesDir   string

	PlayerName  string
	UUID        string // no hyphens
	AccessToken string
	UserType    string

	LauncherName    string
	LauncherVersion string

	ResolutionWidth  int
	ResolutionHeight int
	Fullscreen       bool

	ExtraJVMArgs  []string
	ExtraGameArgs []string
	LogConfigPath string
}

// Build returns the full argv array, including the Java executable.
func Build(opts Options) ([]string, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}

	env := opts.Environment
	if env.Features == nil {
		env.Features = map[string]bool{}
	}
	env.Features["is_demo_user"] = false
	env.Features["has_quick_plays_support"] = false
	env.Features["has_custom_resolution"] = opts.ResolutionWidth > 0 && opts.ResolutionHeight > 0

	classpath, err := meta.Classpath(opts.ClientJar, opts.LibrariesDir, opts.Libraries)
	if err != nil {
		return nil, err
	}

	assetIndex := opts.Version.Assets
	if opts.Version.AssetIndex != nil && opts.Version.AssetIndex.ID != "" {
		assetIndex = opts.Version.AssetIndex.ID
	}
	userType := opts.UserType
	if userType == "" {
		userType = "legacy"
	}
	accessToken := opts.AccessToken
	if accessToken == "" {
		accessToken = "0"
	}
	launcherName := opts.LauncherName
	if launcherName == "" {
		launcherName = "MC-Launcher"
	}
	launcherVersion := opts.LauncherVersion
	if launcherVersion == "" {
		launcherVersion = version.Version
	}
	versionType := opts.Version.Type
	if versionType == "" {
		versionType = "release"
	}

	vars := map[string]string{
		"auth_player_name":  opts.PlayerName,
		"auth_uuid":         opts.UUID,
		"auth_access_token": accessToken,
		"auth_xuid":         "",
		"clientid":          "",
		"user_type":         userType,
		"user_properties":   "{}",
		"version_name":      opts.Version.ID,
		"version_type":      versionType,
		"game_directory":    opts.GameDir,
		"assets_root":       opts.AssetsDir,
		"assets_index_name": assetIndex,
		"game_assets":       opts.AssetsDir,
		"natives_directory": opts.NativesDir,
		"launcher_name":     launcherName,
		"launcher_version":  launcherVersion,
		"classpath":         classpath,
		"resolution_width":  strconv.Itoa(opts.ResolutionWidth),
		"resolution_height": strconv.Itoa(opts.ResolutionHeight),
	}

	logArg := loggingArgument(opts.Version, opts.LogConfigPath)
	args := []string{opts.JavaPath}

	if opts.Version.Arguments != nil {
		jvm := flatten(opts.Version.Arguments.JVM, env)
		if env.OS == "osx" && !hasArg(jvm, "-XstartOnFirstThread") {
			// LWJGL/GLFW must run on the first thread on macOS. Older cached
			// metadata may have lost this argument; never launch without it.
			jvm = append(jvm, "-XstartOnFirstThread")
		}
		if !hasArg(jvm, "-cp") {
			jvm = append(jvm, "-cp", "${classpath}")
		}
		if !hasPrefix(jvm, "-Djava.library.path=") {
			jvm = append(jvm, "-Djava.library.path=${natives_directory}")
		}
		if logArg != "" && !hasPrefix(jvm, "-Dlog4j.configurationFile=") {
			jvm = append(jvm, logArg)
		}
		jvm = append(jvm, opts.ExtraJVMArgs...)
		args = append(args, jvm...)
		args = append(args, opts.Version.MainClass)

		game := flatten(opts.Version.Arguments.Game, env)
		args = append(args, game...)
		if opts.Fullscreen && !hasArg(game, "--fullscreen") {
			args = append(args, "--fullscreen")
		}
		if opts.ResolutionWidth > 0 && opts.ResolutionHeight > 0 && !hasArg(game, "--width") {
			args = append(args, "--width", strconv.Itoa(opts.ResolutionWidth), "--height", strconv.Itoa(opts.ResolutionHeight))
		}
		args = append(args, opts.ExtraGameArgs...)
	} else {
		// Legacy versions have no arguments.jvm. The launcher must supply the
		// classpath and native path itself. Whether 1.12.2 also needs
		// -XstartOnFirstThread remains D-03 until tested on the target Mac.
		args = append(args, "-Djava.library.path=${natives_directory}")
		if logArg != "" {
			args = append(args, logArg)
		}
		args = append(args, opts.ExtraJVMArgs...)
		args = append(args, "-cp", "${classpath}")
		args = append(args, opts.Version.MainClass)

		legacy, err := splitArgs(opts.Version.MinecraftArguments)
		if err != nil {
			return nil, fmt.Errorf("split minecraftArguments: %w", err)
		}
		args = append(args, legacy...)
		if opts.Fullscreen {
			args = append(args, "--fullscreen")
		}
		if opts.ResolutionWidth > 0 && opts.ResolutionHeight > 0 {
			args = append(args, "--width", strconv.Itoa(opts.ResolutionWidth), "--height", strconv.Itoa(opts.ResolutionHeight))
		}
		args = append(args, opts.ExtraGameArgs...)
	}

	args = ensureRequiredGameArgs(args, map[string]string{
		"--username":    opts.PlayerName,
		"--version":     opts.Version.ID,
		"--gameDir":     opts.GameDir,
		"--assetsDir":   opts.AssetsDir,
		"--assetIndex":  assetIndex,
		"--uuid":        opts.UUID,
		"--accessToken": accessToken,
		"--userType":    userType,
	})

	for i := range args {
		replaced, err := replace(args[i], vars)
		if err != nil {
			return nil, err
		}
		args[i] = replaced
	}
	return args, nil
}

func (o Options) validate() error {
	switch {
	case o.Version == nil:
		return fmt.Errorf("version is required")
	case o.Version.MainClass == "":
		return fmt.Errorf("version %q has no mainClass", o.Version.ID)
	case o.JavaPath == "":
		return fmt.Errorf("java path is required")
	case o.GameDir == "":
		return fmt.Errorf("game directory is required")
	case o.AssetsDir == "":
		return fmt.Errorf("assets directory is required")
	case o.NativesDir == "":
		return fmt.Errorf("natives directory is required")
	case o.ClientJar == "":
		return fmt.Errorf("client jar is required")
	case o.PlayerName == "":
		return fmt.Errorf("player name is required")
	case o.UUID == "":
		return fmt.Errorf("player uuid is required")
	}
	return nil
}

func flatten(arguments []meta.Argument, env meta.Environment) []string {
	var out []string
	for _, argument := range arguments {
		if meta.Allowed(argument.Rules, env) {
			out = append(out, argument.Values...)
		}
	}
	return out
}

func ensureRequiredGameArgs(args []string, required map[string]string) []string {
	flags := make([]string, 0, len(required))
	for flag := range required {
		flags = append(flags, flag)
	}
	sort.Strings(flags)
	for _, flag := range flags {
		if hasArg(args, flag) {
			continue
		}
		args = append(args, flag, required[flag])
	}
	return args
}

func loggingArgument(version *meta.VersionDetail, path string) string {
	if path == "" || version == nil || version.Logging == nil || version.Logging.Client == nil {
		return ""
	}
	argument := version.Logging.Client.Argument
	if argument == "" {
		return ""
	}
	return strings.ReplaceAll(argument, "${path}", path)
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func hasPrefix(args []string, prefix string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func replace(value string, vars map[string]string) (string, error) {
	for key, replacement := range vars {
		value = strings.ReplaceAll(value, "${"+key+"}", replacement)
	}
	if strings.Contains(value, "${") {
		return "", fmt.Errorf("unresolved placeholder in %q", value)
	}
	return value, nil
}

// splitArgs splits a legacy minecraftArguments template. Paths are replaced
// after splitting, so spaces inside paths do not split an argument.
func splitArgs(input string) ([]string, error) {
	var out []string
	var current strings.Builder
	var quote rune
	escaped := false

	flush := func() {
		if current.Len() > 0 {
			out = append(out, current.String())
			current.Reset()
		}
	}

	for _, r := range input {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
		case ' ', '\t', '\n', '\r':
			flush()
		default:
			current.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	if escaped {
		current.WriteRune('\\')
	}
	flush()
	return out, nil
}
