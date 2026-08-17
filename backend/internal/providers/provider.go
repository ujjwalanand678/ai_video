package providers

import (
	"context"
)

// VideoProvider abstracts external and internal video generation APIs.
type VideoProvider interface {
	// Generate generates a video based on the request and saves it to the output directory.
	Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error)
}
