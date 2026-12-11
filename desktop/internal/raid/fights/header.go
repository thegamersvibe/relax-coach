package fights

import "strconv"

// Header.Raw is a version followed by fixed key/value pairs, not a combat line.
func readHeader(r *Run, raw []string) {
	if len(raw) == 0 {
		return
	}
	r.LogVersion, _ = strconv.ParseInt(raw[0], 10, 64)
	for i := 1; i+1 < len(raw); i += 2 {
		switch raw[i] {
		case "BUILD_VERSION":
			r.Build = raw[i+1]
		case "ADVANCED_LOG_ENABLED":
			r.Advanced = raw[i+1] == "1"
		}
	}
}

// sameLogFormat reports whether two headers give a run the same format
// fields (log version, build, advanced logging). A run keeps one of each, so
// it never continues across a header that changes them.
func sameLogFormat(a, b []string) bool {
	var x, y Run
	readHeader(&x, a)
	readHeader(&y, b)
	return x.LogVersion == y.LogVersion && x.Build == y.Build && x.Advanced == y.Advanced
}
