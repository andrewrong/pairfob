package main

import (
	"fmt"
	"os"

	"pairfob/internal/workspace"
)

// prepareUploadDir refuses a bad PAIRFOB_UPLOAD_DIR and creates the upload
// directory (0700) when it is set and missing.
func prepareUploadDir() error {
	dir, err := workspace.UploadDir()
	if err != nil {
		return err
	}
	if os.Getenv(workspace.UploadDirEnv) == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: create upload directory: %w", workspace.UploadDirEnv, err)
	}
	return nil
}
