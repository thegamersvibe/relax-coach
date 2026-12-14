package upload

import "testing"

func TestEmbeddedByteLimits(t *testing.T) {
	want := byteLimits{Part: 40 * 1024 * 1024, Raw: 2 * 1024 * 1024 * 1024, Member: 4 * 1024 * 1024, Night: 8 * 1024 * 1024, NightRaw: 32 * 1024 * 1024, Queue: 64 * 1024 * 1024, Response: 256 * 1024, Reader: 64 * 1024, Line: 4096, Baseline: 256 * 1024, RaidRules: 256 * 1024, Prep: 1024 * 1024}
	got, err := parseByteLimits(limitsJSON)
	if err != nil || got != want {
		t.Fatalf("limits %+v: %v", got, err)
	}
	if PartMaxBytes != want.Part || RawMaxBytes != want.Raw || MemberRawBytes != want.Member || NightMaxBytes != want.Night || NightMaxRawBytes != want.NightRaw || maxQueueBytes != want.Queue || PrepMaxBytes != want.Prep {
		t.Fatal("transport does not use embedded limits")
	}
	for _, data := range []string{"", "{}", string(limitsJSON) + "{}", "{\"partBytes\":\"bad\"}"} {
		if _, err := parseByteLimits([]byte(data)); err == nil {
			t.Fatalf("accepted invalid limits %q", data)
		}
	}
}
