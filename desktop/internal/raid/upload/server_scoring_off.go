//go:build !serverscoringlive

package upload

// ServerScoringLive is the release switch for upload-only: the app names the
// nights with the find pass and sends the raw log alone, and the site's worker
// scores it. Off in this release: the site publishes no worker score until its
// server_scoring_publish setting is on, which no device-readable route exposes,
// so an upload-only night would never get a published score. Off keeps the
// 1.9.7 behavior: local scoring, night files and the raw upload. A later
// release turns it on once the site publishes worker scores.
//
// The flag-on build (-tags serverscoringlive, server_scoring_live.go) is
// tested in CI so the flip is a one-line change of this default.
const ServerScoringLive = false
