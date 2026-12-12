//go:build serverscoringlive

package upload

// ServerScoringLive in the flag-on build (1.9.8 releases build with this tag):
// upload-only is offered to officers only while the site's /me says its
// server_scoring_publish setting is on (server_scoring.go), so the site turns
// server scoring on or off with no new app release.
const ServerScoringLive = true
