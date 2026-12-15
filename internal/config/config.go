package config

import (
	"errors"
	"io/fs"
	"os"

	"gopkg.in/ini.v1"
)

// Load reads the INI file at path. A missing file yields an empty config.
func Load(path string) (*ini.File, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return ini.Empty(), nil
	}
	return ini.Load(path)
}
