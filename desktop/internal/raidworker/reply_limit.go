package raidworker

import (
	"encoding/json"
	"strings"
)

// #7 raidLogManifest.ts bounds each source to 60 raw parts, one index,
// 100 nights, 256 logger characters, 4096 header characters and two 80-char
// timestamps. Measure the actual JSON envelope, including BOTH manifest part
// descriptors and signed-download descriptors. Text uses worst-case escaping.
// The site does not bound signed URLs or accumulated baseline coverage: reserve
// 2048 URL bytes, 256 path bytes and 201 roots per source, then add 25% headroom.
// These are explicit transport allowances, not invented server schema limits.
const maxRawParts = 60
const replyURLAllowance = 2048
const replyPathAllowance = 256

var maxControlReplyBytes = sourceReplyBudget()

func sourceReplyBudget() int64 {
	h := strings.Repeat("f", 64)
	p := RawPart{Object: Object{SHA256: h, Bytes: maxPartBytes}, RawSHA256: h, RawBytes: maxRawBytes}
	m := Manifest{FormatVersion: 1, RawHash: h, RawBytes: maxRawBytes, PartCount: maxRawParts, PartsDigest: h,
		Logger: strings.Repeat("\x00", 256), Header: strings.Repeat("\x00", 4096),
		FirstLineTime: strings.Repeat("\x00", 80), LastLineTime: strings.Repeat("\x00", 80),
		Index: &Object{SHA256: h, Bytes: 1 << 20}}
	for i := 0; i < maxRawParts; i++ {
		m.Parts = append(m.Parts, p)
	}
	for i := 0; i < 100; i++ {
		m.NightIDs = append(m.NightIDs, h)
	}
	s := Source{Role: "baseline", Manifest: m}
	for i := 0; i < maxSources; i++ {
		s.Coverage = append(s.Coverage, h)
	}
	for i := 0; i < maxRawParts+1; i++ {
		s.Parts = append(s.Parts, Download{Object: p.Object, Path: strings.Repeat("x", replyPathAllowance), SignedURL: strings.Repeat("x", replyURLAllowance)})
	}
	// Only size the schema envelope; this is not a manifest or a proof claim.
	b, _ := json.Marshal(s)
	base := int64(len(b))*maxSources + 22000 + 1024 // receipt + response framing/requirements
	return base + base/4
}
