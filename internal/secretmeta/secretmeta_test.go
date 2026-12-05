package secretmeta_test

import (
	"testing"

	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/secretmeta"
)

func TestPreserveKeepsStoredClassification(t *testing.T) {
	prev := backend.Item{Kind: "login", URL: "https://github.com", Username: "octocat"}
	meta := secretmeta.Preserve(prev, true, backend.Meta{})
	if meta.Kind != "login" || meta.URL != prev.URL || meta.Username != prev.Username {
		t.Fatalf("stored classification lost: %+v", meta)
	}
}

func TestPreserveNonLoginClearsLoginFields(t *testing.T) {
	prev := backend.Item{Kind: "login", URL: "https://github.com", Username: "octocat"}
	meta := secretmeta.Preserve(prev, true, backend.Meta{Kind: "token"})
	if meta.URL != "" || meta.Username != "" {
		t.Fatalf("login fields survived a non-login kind: %+v", meta)
	}
}

func TestPreserveMissingRecordDoesNotInventFields(t *testing.T) {
	meta := secretmeta.Preserve(backend.Item{}, false, backend.Meta{})
	if meta.Kind != "" || meta.URL != "" || meta.Username != "" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
}

func TestMergeFlagsKeepsUnchangedLoginFields(t *testing.T) {
	prev := backend.Item{Kind: "login", URL: "https://github.com", Username: "octocat"}
	meta := secretmeta.MergeFlags(prev, true, backend.Meta{Kind: "login"}, false, false, false)
	if meta.URL != prev.URL || meta.Username != prev.Username {
		t.Fatalf("unchanged flags should inherit: %+v", meta)
	}
}

func TestMergeFlagsExplicitEmptyClearsURL(t *testing.T) {
	prev := backend.Item{Kind: "login", URL: "https://github.com", Username: "octocat"}
	meta := secretmeta.MergeFlags(prev, true, backend.Meta{Kind: "login"}, false, true, false)
	if meta.URL != "" {
		t.Fatalf("explicit empty URL should clear: %+v", meta)
	}
	if meta.Username != prev.Username {
		t.Fatalf("username should be inherited: %+v", meta)
	}
}

func TestMergeFlagsChangedKindClearsLoginFields(t *testing.T) {
	prev := backend.Item{Kind: "login", URL: "https://github.com", Username: "octocat"}
	meta := secretmeta.MergeFlags(prev, true, backend.Meta{Kind: "note"}, true, false, false)
	if meta.Kind != "note" || meta.URL != "" || meta.Username != "" {
		t.Fatalf("login fields survived a kind change: %+v", meta)
	}
}
