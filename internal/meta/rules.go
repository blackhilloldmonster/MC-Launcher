package meta

import (
	"context"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Environment is the platform description used by rules evaluation.
type Environment struct {
	OS        string // "osx" for darwin
	Arch      string // "x86" for amd64, "arm64" for arm64
	OSVersion string
	Features  map[string]bool
}

// CurrentEnvironment describes the machine running the launcher. The target
// machine is Intel macOS, but tests and development builds may override it.
func CurrentEnvironment() Environment {
	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "osx"
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86"
	case "arm64":
		arch = "arm64"
	}
	return Environment{
		OS:        osName,
		Arch:      arch,
		OSVersion: macOSVersion(),
		Features:  map[string]bool{},
	}
}

func macOSVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Allowed evaluates a rule list. No rules means enabled. With rules, the
// initial state is disabled and the last matching rule wins.
func Allowed(rules []Rule, env Environment) bool {
	if len(rules) == 0 {
		return true
	}
	allowed := false
	for _, rule := range rules {
		if rule.matches(env) {
			allowed = strings.EqualFold(rule.Action, "allow")
		}
	}
	return allowed
}

func (r Rule) matches(env Environment) bool {
	if r.OS != nil {
		if r.OS.Name != "" && r.OS.Name != env.OS {
			return false
		}
		if r.OS.Arch != "" && r.OS.Arch != env.Arch {
			return false
		}
		if r.OS.Version != "" {
			ok, err := regexp.MatchString(r.OS.Version, env.OSVersion)
			if err != nil || !ok {
				return false
			}
		}
	}
	for key, want := range r.Features {
		if env.Features[key] != want {
			return false
		}
	}
	return true
}
