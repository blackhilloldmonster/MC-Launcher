package controller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "controller.json")
	p := Default("Xbox Wireless Controller")
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Device != p.Device || got.Bindings["jump"] != "button.a" {
		t.Fatalf("profile = %+v", got)
	}
}

func TestProfileRejectsUnknownTokens(t *testing.T) {
	p := Profile{Bindings: map[string]string{"jump": "button.unknown"}}
	if err := p.Validate(); err == nil {
		t.Fatal("unknown input should fail")
	}
	p = Profile{Bindings: map[string]string{"unknownAction": "button.a"}}
	if err := p.Validate(); err == nil {
		t.Fatal("unknown action should fail")
	}
}

func TestMissingProfile(t *testing.T) {
	p, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || p.Bindings == nil {
		t.Fatalf("profile = %+v, err = %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "missing.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected file")
	}
}
