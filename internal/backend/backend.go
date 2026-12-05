package backend

import (
	"context"
	"time"
)

// Capabilities describes backend behavior.
type Capabilities struct {
	CanWrite bool
	CanList  bool
	// Interactive reports that reads may prompt the user (for example the
	// macOS keychain). It is advisory: it is shown by `kc plugin list` and must
	// not be used to skip a backend in a non-interactive context.
	Interactive  bool
	NeedsNetwork bool
	// HasMetadata reports whether the backend persists Kind/URL/Username.
	HasMetadata bool
}

// Item is list metadata without a secret value.
type Item struct {
	Name     string
	Note     string
	Expires  *time.Time
	Kind     string
	URL      string
	Username string
}

// Meta accompanies Set operations.
//
// Only the file store persists Kind, URL and Username; backends that cannot
// store metadata (keychain, env, link) ignore them.
type Meta struct {
	Note     string
	Expires  *time.Time
	Kind     string
	URL      string
	Username string
}

// Backend is a named secret store instance.
type Backend interface {
	InstanceName() string
	Kind() string
	Caps() Capabilities
	Available(ctx context.Context) (bool, string, error)
	Get(ctx context.Context, name string) ([]byte, error)
	List(ctx context.Context) ([]Item, error)
	Set(ctx context.Context, name string, value []byte, meta Meta) error
	Delete(ctx context.Context, name string) error
}

// SourceProvider is implemented by backends that can name where a value came
// from without exposing the value. The resolver uses it for source labels; a
// backend that does not implement it simply reports no source.
type SourceProvider interface {
	GetWithSource(ctx context.Context, name string) ([]byte, string, error)
}

// SourceNamer is implemented by backends that can label an already-listed
// name (for `ls`), where the value itself is not read.
type SourceNamer interface {
	SourceFor(name string) string
}

// Factory builds a backend from config.
type Factory func(ctx context.Context, instanceName string, spec any) (Backend, error)
