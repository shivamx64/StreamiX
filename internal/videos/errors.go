package videos

import "errors"

var (
	ErrNotFound          = errors.New("video not found")
	ErrForbidden         = errors.New("video does not belong to user")
	ErrNotReady          = errors.New("video is not ready for playback")
	ErrInvalidVideo      = errors.New("invalid video")
	ErrUploadFailed      = errors.New("upload failed")
	ErrInvalidTransition = errors.New("invalid video status transition")
	ErrQueueUnavailable  = errors.New("video processing queue unavailable")
)
