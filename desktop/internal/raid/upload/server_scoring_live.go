//go:build serverscoringlive

package upload

// ServerScoringLive in the flag-on build: upload-only is offered to officers.
// No release is built with this tag; CI tests it so the default can be
// flipped safely once the site publishes worker scores (server_scoring_off.go).
const ServerScoringLive = true
