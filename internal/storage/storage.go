package storage

import (
	"context"
	"io"
	"time"
)

// File represents a stored object.
type File struct {
	Key  string
	Size int64
}

// Object is an opened storage object. Content streams the object and must
// be closed by the caller. Size, ContentType, and ModTime are populated
// when the backend can provide them.
type Object struct {
	Key         string
	Size        int64
	ContentType string
	ModTime     time.Time
	Content     io.ReadCloser
}

// Storage defines file storage operations.
type Storage interface {
	Save(
		ctx context.Context,
		key string,
		reader io.Reader,
	) (*File, error)

	// Open streams an object without loading it into memory. Callers must
	// close Object.Content.
	Open(
		ctx context.Context,
		key string,
	) (*Object, error)

	Delete(
		ctx context.Context,
		key string,
	) error
}
