package archive

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const RawLimitBytes int64 = 5_000_000_000

func EnsureCapacity(rawDir string, nextSnapshotMax, limit int64) error {
	if nextSnapshotMax < 0 || limit < 1 || nextSnapshotMax > limit {
		return fmt.Errorf("invalid raw archive size limit")
	}
	if _, err := os.Stat(rawDir); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	var existing int64
	err := filepath.WalkDir(rawDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		existing += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	if existing > limit-nextSnapshotMax {
		return fmt.Errorf("raw archive is %d bytes; configured download could exceed the %d byte limit", existing, limit)
	}
	return nil
}
