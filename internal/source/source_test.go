package source

import "testing"

func TestChinaRewriteTable(t *testing.T) {
	tests := []struct {
		name      string
		kind      Kind
		raw       string
		versionID string
		want      string
		ok        bool
	}{
		{
			name: "manifest",
			kind: KindManifest,
			raw:  "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
			want: "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
			ok:   true,
		},
		{
			name:      "version",
			kind:      KindVersion,
			raw:       "https://piston-meta.mojang.com/v1/packages/887a5fdc8c9725fba84b94b474302720509ad814/1.21.11.json",
			versionID: "1.21.11",
			want:      "https://bmclapi2.bangbang93.com/version/1.21.11/json",
			ok:        true,
		},
		{
			name: "client",
			kind: KindClient,
			raw:  "https://piston-data.mojang.com/v1/objects/ba2df812c2d12e0219c489c4cd9a5e1f0760f5bd/client.jar",
			want: "https://bmclapi2.bangbang93.com/v1/objects/ba2df812c2d12e0219c489c4cd9a5e1f0760f5bd/client.jar",
			ok:   true,
		},
		{
			name: "asset index",
			kind: KindAssetIndex,
			raw:  "https://piston-meta.mojang.com/v1/packages/551c96751eff911e61eaacb1d77f4364041f867f/29.json",
			want: "https://bmclapi2.bangbang93.com/v1/packages/551c96751eff911e61eaacb1d77f4364041f867f/29.json",
			ok:   true,
		},
		{
			name: "asset",
			kind: KindAsset,
			raw:  "https://resources.download.minecraft.net/b6/b62ca8ec10d07e6bf5ac8dae0c8c1d2e6a1e3356",
			want: "https://bmclapi2.bangbang93.com/assets/b6/b62ca8ec10d07e6bf5ac8dae0c8c1d2e6a1e3356",
			ok:   true,
		},
		{
			name: "library",
			kind: KindLibrary,
			raw:  "https://libraries.minecraft.net/at/yawk/lz4/lz4-java/1.8.1/lz4-java-1.8.1.jar",
			want: "https://bmclapi2.bangbang93.com/maven/at/yawk/lz4/lz4-java/1.8.1/lz4-java-1.8.1.jar",
			ok:   true,
		},
		{
			name: "logging is not mirrored",
			kind: KindLogging,
			raw:  "https://piston-data.mojang.com/v1/objects/39384bd14c0606d812afec88d8aff595b2587dd9/client-1.21.2.xml",
			ok:   false,
		},
		{
			name: "unknown host",
			kind: KindUnknown,
			raw:  "https://example.com/a.jar",
			ok:   false,
		},
		{
			name: "already mirrored",
			kind: KindAsset,
			raw:  "https://bmclapi2.bangbang93.com/assets/b6/b62ca8ec10d07e6bf5ac8dae0c8c1d2e6a1e3356",
			want: "https://bmclapi2.bangbang93.com/assets/b6/b62ca8ec10d07e6bf5ac8dae0c8c1d2e6a1e3356",
			ok:   true,
		},
		{
			name: "preserves query",
			kind: KindLibrary,
			raw:  "https://libraries.minecraft.net/a/b.jar?token=x",
			want: "https://bmclapi2.bangbang93.com/maven/a/b.jar?token=x",
			ok:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ChinaSource().Rewrite(tt.kind, tt.raw, tt.versionID)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v (got %q)", ok, tt.ok, got)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOfficialRewriteIsIdentity(t *testing.T) {
	raw := "https://piston-meta.mojang.com/v1/packages/x/1.21.11.json"
	got, ok := OfficialSource().Rewrite(KindVersion, raw, "1.21.11")
	if !ok || got != raw {
		t.Fatalf("official rewrite = %q, %v", got, ok)
	}
}

func TestSnapshotCandidates(t *testing.T) {
	auto, err := NewSnapshot(Auto)
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://resources.download.minecraft.net/aa/bb"
	cands := auto.Candidates(KindAsset, raw, "")
	if len(cands) != 2 {
		t.Fatalf("auto candidates = %d, want 2", len(cands))
	}
	if cands[0].Source.ID != China || cands[0].URL == raw {
		t.Fatalf("first candidate = %+v", cands[0])
	}
	if cands[1].Source.ID != Official || cands[1].URL != raw {
		t.Fatalf("second candidate = %+v", cands[1])
	}

	official, err := NewSnapshot(Official)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := official.Resolve(KindAsset, raw, ""); !ok || got != raw {
		t.Fatalf("official resolve = %q, %v", got, ok)
	}
}

func TestSnapshotLoggingFallsBackToOfficial(t *testing.T) {
	auto, err := NewSnapshot(Auto)
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://piston-data.mojang.com/v1/objects/39384bd14c0606d812afec88d8aff595b2587dd9/client-1.21.2.xml"
	cands := auto.Candidates(KindLogging, raw, "1.21.11")
	if len(cands) != 1 || cands[0].Source.ID != Official || cands[0].URL != raw {
		t.Fatalf("logging candidates = %+v", cands)
	}
}

func TestSnapshotUnknownURLFallsBackToOfficial(t *testing.T) {
	auto, err := NewSnapshot(Auto)
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://example.com/a.jar"
	cands := auto.Candidates(KindUnknown, raw, "")
	if len(cands) != 1 || cands[0].Source.ID != Official || cands[0].URL != raw {
		t.Fatalf("unknown candidates = %+v", cands)
	}
}

func TestSnapshotAlreadyMirroredIsDeduped(t *testing.T) {
	auto, err := NewSnapshot(Auto)
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://bmclapi2.bangbang93.com/assets/aa/bb"
	cands := auto.Candidates(KindAsset, raw, "")
	if len(cands) != 1 || cands[0].Source.ID != China || cands[0].URL != raw {
		t.Fatalf("deduped candidates = %+v", cands)
	}
}

func TestNewSnapshotCustomRequiresBase(t *testing.T) {
	if _, err := NewSnapshot(Custom); err == nil {
		t.Fatal("expected custom source error")
	}
	if _, err := NewSnapshot("bogus"); err == nil {
		t.Fatal("expected unknown source error")
	}
}

func TestKindOfURL(t *testing.T) {
	tests := map[string]Kind{
		"https://resources.download.minecraft.net/aa/bb":                  KindAsset,
		"https://libraries.minecraft.net/a/b.jar":                         KindLibrary,
		"https://piston-data.mojang.com/v1/objects/x/client.jar":          KindClient,
		"https://piston-data.mojang.com/v1/objects/x/client-1.21.2.xml":   KindLogging,
		"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json": KindManifest,
		"https://piston-meta.mojang.com/v1/packages/x/1.21.11.json":       KindVersion,
		"https://example.com/a.jar":                                       KindUnknown,
	}
	for raw, want := range tests {
		if got := KindOfURL(raw); got != want {
			t.Errorf("KindOfURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
