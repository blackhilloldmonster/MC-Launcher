package source

import (
	"net/url"
	"strings"
)

// rewriteChina maps official URLs to the paths verified in NET-00. It is pure
// and never performs network I/O.
func rewriteChina(kind Kind, rawURL, versionID string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "bmclapi2.bangbang93.com" {
		return rawURL, true
	}
	switch kind {
	case KindManifest:
		if (host == "piston-meta.mojang.com" || host == "launchermeta.mojang.com") &&
			(strings.HasSuffix(u.Path, "version_manifest_v2.json") || strings.HasSuffix(u.Path, "version_manifest.json")) {
			return joinURL(ChinaBaseURL, "/mc/game/version_manifest_v2.json", u.RawQuery), true
		}
	case KindVersion:
		if versionID != "" && (host == "piston-meta.mojang.com" || host == "launchermeta.mojang.com") &&
			strings.Contains(u.Path, "/v1/packages/") {
			return joinURL(ChinaBaseURL, "/version/"+url.PathEscape(versionID)+"/json", u.RawQuery), true
		}
	case KindClient:
		if host == "piston-data.mojang.com" {
			parts := splitPath(u.Path)
			if len(parts) == 4 && parts[0] == "v1" && parts[1] == "objects" && parts[3] == "client.jar" {
				return joinURL(ChinaBaseURL, "/v1/objects/"+parts[2]+"/client.jar", u.RawQuery), true
			}
		}
	case KindAssetIndex:
		if (host == "piston-meta.mojang.com" || host == "launchermeta.mojang.com") &&
			strings.Contains(u.Path, "/v1/packages/") {
			return joinURL(ChinaBaseURL, u.Path, u.RawQuery), true
		}
	case KindAsset:
		if host == "resources.download.minecraft.net" {
			return joinURL(ChinaBaseURL, "/assets"+u.Path, u.RawQuery), true
		}
	case KindLibrary:
		if host == "libraries.minecraft.net" {
			return joinURL(ChinaBaseURL, "/maven"+u.Path, u.RawQuery), true
		}
	case KindLogging:
		// NET-00: BMCLAPI does not mirror the logging config. Fall back to
		// the official URL instead of guessing a path.
		return "", false
	}
	return "", false
}

func joinURL(base, pathPart, rawQuery string) string {
	out := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(pathPart, "/")
	if rawQuery != "" {
		out += "?" + rawQuery
	}
	return out
}

func splitPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}
