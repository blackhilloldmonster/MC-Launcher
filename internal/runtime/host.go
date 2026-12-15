package runtime

import goruntime "runtime"

// HostArch returns the managed-runtime arch label for the running binary.
func HostArch() string {
	switch goruntime.GOARCH {
	case "arm64":
		return "arm64"
	case "amd64":
		return "x86_64"
	default:
		return goruntime.GOARCH
	}
}

// HostPlatform returns the managed-runtime platform directory.
func HostPlatform() string {
	if HostArch() == "arm64" {
		return "macos-arm64"
	}
	return "macos-x86_64"
}

// MetaArch returns the arch token used by Mojang version rules.
func MetaArch() string {
	if HostArch() == "arm64" {
		return "arm64"
	}
	return "x86"
}
