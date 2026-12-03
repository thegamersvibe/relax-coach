package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Keep extensions opaque (including large numbers) when updating either journal.
func restoreDecodeJSON(data []byte, known any, extra *map[string]json.RawMessage, keys ...string) error {
	if err := json.Unmarshal(data, known); err != nil {
		return err
	}
	if err := json.Unmarshal(data, extra); err != nil {
		return err
	}
	for _, key := range keys {
		delete(*extra, key)
	}
	return nil
}
func restoreEncodeJSON(known any, extra map[string]json.RawMessage) ([]byte, error) {
	data, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for key, value := range extra {
		if _, known := fields[key]; !known {
			fields[key] = value
		}
	}
	return json.Marshal(fields)
}
func (e *restoreEntry) UnmarshalJSON(data []byte) error {
	type known restoreEntry
	return restoreDecodeJSON(data, (*known)(e), &e.Extra, "source", "destination", "type", "sha256")
}
func (e restoreEntry) MarshalJSON() ([]byte, error) {
	type known restoreEntry
	return restoreEncodeJSON(known(e), e.Extra)
}
func (m *restoreManifest) UnmarshalJSON(data []byte) error {
	type known restoreManifest
	return restoreDecodeJSON(data, (*known)(m), &m.Extra, "schema", "entries")
}
func (m restoreManifest) MarshalJSON() ([]byte, error) {
	type known restoreManifest
	return restoreEncodeJSON(known(m), m.Extra)
}

// Intent extensions must not disappear when the intent is finalized. Conflicting
// opaque values cannot be reconciled safely: retain both journals unchanged.
func restoreMergeJSON(a, b map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	merged := make(map[string]json.RawMessage)
	for key, value := range a {
		merged[key] = value
	}
	for key, value := range b {
		if old, exists := merged[key]; exists {
			var left, right bytes.Buffer
			if json.Compact(&left, old) != nil || json.Compact(&right, value) != nil || !bytes.Equal(left.Bytes(), right.Bytes()) {
				return nil, fmt.Errorf("conflicting restore journal extension %q", key)
			}
		}
		merged[key] = value
	}
	return merged, nil
}
func restoreSameEntry(a, b restoreEntry) bool {
	return a.Source == b.Source && a.Destination == b.Destination && a.Type == b.Type && a.SHA256 == b.SHA256
}
