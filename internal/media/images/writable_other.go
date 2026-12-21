//go:build !unix

package images

import (
	"fmt"
	"os"
)

// writable returns nil if dir is an existing directory. There is no access(2) here (Windows), so the
// permissions are not asked; Windows also ignores the read-only attribute on directories. Nothing is written.
func writable(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}
