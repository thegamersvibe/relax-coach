package raidrules

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"testing"
)

func TestAurasEmbeddedFactory(t *testing.T) {
	writer, err := Auras()
	if err != nil {
		t.Fatal(err)
	}
	if writer.Kind() != "auras" {
		t.Fatal("wrong extra")
	}
	var registry browse.Registry
	if err := registry.Register(writer); err != nil {
		t.Fatal(err)
	}
}
