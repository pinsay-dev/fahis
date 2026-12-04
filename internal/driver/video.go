package driver

import "context"

// VideoRecorder records the device screen for one attempt (SPEC §17.3). Videos are never redacted.
type VideoRecorder interface {
	// Start begins recording; the returned recording must be stopped exactly once.
	Start(ctx context.Context, name string) (VideoRecording, error)
}

// VideoRecording is one running recording.
type VideoRecording interface {
	// Stop ends the recording and writes the video to dst (a host path, mode 0600). It is bounded by ctx.
	Stop(ctx context.Context, dst string) error
}
