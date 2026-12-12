//go:build !serverscoringlive

package upload

// ServerScoringLive is the release switch for upload-only: the app names the
// nights with the find pass and sends the raw log alone, and the site's worker
// scores it. Off in the default build: the site publishes no worker score until its
// server_scoring_publish setting is on. Off keeps the 1.9.7 behavior: local
// scoring, night files and the raw upload, and the site's switch is never
// asked for.
//
// The flag-on build (-tags serverscoringlive, server_scoring_live.go) is what
// 1.9.8 releases ship: it also needs the site's /me serverScoring true.
const ServerScoringLive = false
