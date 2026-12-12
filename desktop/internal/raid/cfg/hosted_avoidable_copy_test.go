package cfg

import "testing"

func TestHostedAvoidableDropRecordCloneOwnership(t *testing.T) {
	original := Config{avoidableDropped: []HostedRefusal{{Reason: "unknown_encounter", Path: "$.avoidable.progressBosses[0]"}}}
	copy := original.clone()
	copy.avoidableDropped[0].Reason = "changed"
	if original.avoidableDropped[0].Reason != "unknown_encounter" {
		t.Fatal("cloned config shares the mutable drop record")
	}
}
