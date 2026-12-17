package main

import "testing"

func TestUpdateProvidersOrder(t *testing.T) {
	t.Setenv("MC_LAUNCHER_UPDATE_BASE", "https://cdn.example.com/mc-launcher")
	providers := updateProviders()
	if len(providers) != 2 {
		t.Fatalf("providers = %d, want 2", len(providers))
	}
	if providers[0].Name() != "endpoint" || providers[1].Name() != "github" {
		t.Fatalf("provider order = %s, %s", providers[0].Name(), providers[1].Name())
	}
}
