package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchManifestFromInjectedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mirror/version_manifest_v2.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"latest":{"release":"1.21.11","snapshot":"1.21.11"},"versions":[{"id":"1.21.11","type":"release","url":"https://example.test/1.21.11.json","time":"2026-01-01T00:00:00Z","releaseTime":"2026-01-01T00:00:00Z","sha1":"abc"}]}`))
	}))
	defer srv.Close()

	m, err := FetchManifestFrom(context.Background(), srv.Client(), srv.URL+"/mirror/version_manifest_v2.json", t.TempDir()+"/manifest.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Versions) != 1 || m.Versions[0].ID != "1.21.11" {
		t.Fatalf("manifest = %+v", m)
	}
}

func TestFetchManifestFromRejectsEmptyURL(t *testing.T) {
	if _, err := FetchManifestFrom(context.Background(), nil, "", "", true); err == nil {
		t.Fatal("expected empty URL error")
	}
}
