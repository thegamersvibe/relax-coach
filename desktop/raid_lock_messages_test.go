package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRaidLockUnlockMessages(t *testing.T) {
	a := &App{}
	_, missing := a.raidSaveLocked()
	messages := []string{errRaidRankLocked.Error(), errRaidTimeLocked.Error(), missing.Error()}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		data, err := json.Marshal(messages)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".raid-lock-messages.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range messages {
		for _, want := range []string{"Raids locked:", "selected account", "save", "link", "officer/admin", "relaxbro.app"} {
			if !strings.Contains(message, want) {
				t.Errorf("lock message omits %q: %s", want, message)
			}
		}
	}
}
