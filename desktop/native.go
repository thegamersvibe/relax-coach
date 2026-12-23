package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html/template"
	"net/url"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/wclog"
)

var reportTemplate = template.Must(template.New("report.html").Funcs(funcs).ParseFS(assets, "report.html"))

// Only this template-owned fragment may be inserted into the native report panel.
// SavedVariables remain ordinary escaped text; they are never template.HTML/JS.
func renderReportBody(v View) (string, error) {
	var out strings.Builder
	err := reportTemplate.ExecuteTemplate(&out, "report-body", v)
	return out.String(), err
}

func nativeToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func renderNativeShell(v View, disabled bool, token string) (string, error) {
	nonce, err := nativeToken()
	if err != nil {
		return "", err
	}
	logo, err := assets.ReadFile("logo.png")
	if err != nil {
		return "", err
	}
	script, err := assets.ReadFile("native_shell.js")
	if err != nil {
		return "", err
	}
	tpl, err := template.New("native_shell.html").Funcs(funcs).Funcs(raidTemplateFuncs()).ParseFS(assets, "report.html", "farm.html", "raid.html", "native_shell.html")
	if err != nil {
		return "", err
	}
	data := struct {
		View                           View
		UpdatesDisabled                bool
		Nonce, Token, InstalledVersion string
		AppVersion, AppUpdateStatus    string
		Logo                           template.URL
		Script                         template.JS
	}{View: v, UpdatesDisabled: disabled, Nonce: nonce, Token: token, InstalledVersion: InstalledCoachVersion(v.Game), AppVersion: Version, AppUpdateStatus: currentAppUpdateStatus(), Logo: template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(logo)), Script: template.JS(script)}
	var out strings.Builder
	err = tpl.ExecuteTemplate(&out, "native_shell.html", data)
	return out.String(), err
}

// Only documentation and this project's release pages may leave the app. No
// executable/file/custom schemes, credentials, alternate ports or lookalike hosts.
func validateExternalURL(raw string) error {
	denied := fmt.Errorf("this link is not an allowed HTTPS documentation or release URL")
	if len(raw) > 2048 || strings.IndexFunc(raw, func(r rune) bool { return r <= 32 || r == 127 }) >= 0 || strings.ContainsAny(raw, "\\") {
		return denied
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") {
		return denied
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == ".." || part == "." {
			return denied
		}
	}
	switch u.Hostname() {
	case "relaxbro.app":
		const prefix = "https://relaxbro.app/link?code="
		code, ok := strings.CutPrefix(raw, prefix)
		if !ok || len(code) != 8 || strings.Trim(code, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789") != "" {
			return denied
		}
	case "github.com":
		if u.Path != "/"+Repo && !strings.HasPrefix(u.Path, "/"+Repo+"/") {
			return denied
		}
	case "www.wowhead.com", "wowhead.com":
		// Match literal guide boundaries, not routes manufactured by decoding.
		// Keep safe escaped text, queries, fragments and the default HTTPS port.
		path := u.EscapedPath()
		pathQuery, _, _ := strings.Cut(raw, "#")
		query, err := url.PathUnescape(u.RawQuery)
		if err != nil || strings.ContainsAny(pathQuery, `"'|`) ||
			strings.Contains(strings.ToLower(path+u.RawQuery), "%2f") ||
			strings.IndexFunc(u.Path+query, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return denied
		}
		parts := strings.Split(path, "/")
		if (len(parts) > 2 && parts[1] == "guide") ||
			(len(parts) > 3 && parts[1] != "" && parts[2] == "guide" && !strings.Contains(strings.SplitN(u.Path, "/", 3)[1], "=")) {
			for _, part := range parts[1:] {
				if part == "" {
					return denied
				}
			}
			break
		}
		// Item links use the literal route, not a decoded/normalized equivalent.
		// Queries, fragments (even empty ones), ports and escapes are refused.
		const prefix = "https://www.wowhead.com/forever/item="
		id, ok := strings.CutPrefix(raw, prefix)
		if !ok || id == "" || strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return denied
		}
	case "www.warcraftlogs.com":
		// The user's own API clients, and the login page the app builds itself.
		if raw != wclog.ClientsPage && !wclog.IsLoginURL(raw) {
			return denied
		}
	case "www.icy-veins.com", "icy-veins.com":
	default:
		return denied
	}
	return nil
}
