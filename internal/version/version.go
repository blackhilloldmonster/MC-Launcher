// Package version holds the application version shared by the launcher,
// updater, and build metadata.
package version

// Version is the release version without a leading "v".
const Version = "0.0.1"

// UpdateBaseURL is the optional domestic CDN base URL, set at build time with
// -ldflags "-X mc-launcher/internal/version.UpdateBaseURL=https://...".
// Empty keeps the GitHub Releases provider as the only update source.
var UpdateBaseURL = ""
