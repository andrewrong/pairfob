package main

import (
	"errors"
	"io/fs"
	"log"
	"os"

	"pairfob/internal/workspace"
)

// prepareUploadDir refuses a relative PAIRFOB_UPLOAD_DIR and checks the upload
// directory, creating it (0700) when the variable is set and it is missing. A
// directory that fails the check is only logged: the daemon still serves, and
// each upload checks again.
func prepareUploadDir() error {
	dir, err := workspace.UploadDir()
	if err != nil {
		return err
	}
	rt, err := workspace.OpenUploadRoot(dir, os.Getenv(workspace.UploadDirEnv) != "")
	switch {
	case err == nil:
		_ = rt.Close()
	case !errors.Is(err, fs.ErrNotExist):
		log.Printf("uploads refused until %s is fixed: %v", dir, err)
	}
	return nil
}
