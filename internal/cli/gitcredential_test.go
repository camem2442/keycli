package cli

import (
	"errors"
	"testing"

	"github.com/camem2442/keycli/internal/kcerrors"
)

func TestGitCredentialRepositoryScope(t *testing.T) {
	for _, tc := range []struct {
		name, mapping, protocol, host, path string
		denied                              bool
	}{
		{"legacy host mapping", "", "https", "github.com", "", false},
		{"exact scoped repo", "sample/repo", "https", "github.com", "sample/repo.git", false},
		{"GitHub spelling", "sample/repo", "https", "GITHUB.COM", "Sample/Repo.git", false},
		{"path not supplied", "sample/repo", "https", "github.com", "", true},
		{"wrong repository", "sample/repo", "https", "github.com", "sample/other.git", true},
		{"wrong protocol", "sample/repo", "http", "github.com", "sample/repo.git", true},
		{"host with port", "sample/repo", "https", "github.com:443", "sample/repo.git", true},
		{"wrong host", "sample/repo", "https", "github.example", "sample/repo.git", true},
		{"malformed mapping", "sample/..", "https", "github.com", "sample/...git", true},
		{"path traversal", "sample/repo", "https", "github.com", "sample/other/../repo.git", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkGitCredentialRepository(tc.mapping, map[string]string{"protocol": tc.protocol, "host": tc.host, "path": tc.path})
			if tc.denied && !errors.Is(err, kcerrors.ErrDenied) || !tc.denied && err != nil {
				t.Fatalf("got %v, expected denied=%t", err, tc.denied)
			}
		})
	}
}
