//go:build unix

package images

import (
	"fmt"
	"os"
	"syscall"
)

// accessWrite is W_OK of access(2): the value is 2 on every Unix system that Go supports.
const accessWrite = 2

// writable returns nil if dir is a directory the process may write to. It asks the OS (access(2) with W_OK),
// so the owner, the permission bits, ACLs and a read-only file system all count. Nothing is written.
func writable(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return syscall.Access(dir, accessWrite)
}
