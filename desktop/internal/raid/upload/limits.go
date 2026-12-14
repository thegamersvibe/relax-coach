package upload

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
)

// Byte budgets are build-time data, not user settings. Keep them out of Go
// literals as required by the raid tree's unchanged architecture gate.
//
//go:embed limits.json
var limitsJSON []byte

type byteLimits struct {
	Part      int64 `json:"partBytes"`
	Raw       int64 `json:"rawBytes"`
	Member    int   `json:"memberBytes"`
	Night     int   `json:"nightBytes"`
	NightRaw  int   `json:"nightRawBytes"`
	Queue     int64 `json:"queueBytes"`
	Response  int   `json:"responseBytes"`
	Reader    int   `json:"readerBytes"`
	Line      int   `json:"lineCapacity"`
	Baseline  int   `json:"baselineBytes"`
	RaidRules int   `json:"raidRulesBytes"`
	Prep      int64 `json:"prepBytes"`
}

var (
	limits           = embeddedByteLimits()
	PartMaxBytes     = limits.Part
	RawMaxBytes      = limits.Raw
	MemberRawBytes   = limits.Member
	NightMaxBytes    = limits.Night
	NightMaxRawBytes = limits.NightRaw
	maxQueueBytes    = limits.Queue
)

func parseByteLimits(data []byte) (byteLimits, error) {
	var v byteLimits
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return v, errors.New("Invalid embedded upload byte limits.")
	}
	for _, n := range []int64{v.Part, v.Raw, int64(v.Member), int64(v.Night), int64(v.NightRaw), v.Queue, int64(v.Response), int64(v.Reader), int64(v.Line), int64(v.Baseline), int64(v.RaidRules), v.Prep} {
		if n <= 0 {
			return v, errors.New("Invalid embedded upload byte limits.")
		}
	}
	return v, nil
}
func embeddedByteLimits() byteLimits {
	v, err := parseByteLimits(limitsJSON)
	if err != nil {
		panic("Invalid embedded upload byte limits.")
	}
	return v
}
