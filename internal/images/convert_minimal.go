//go:build minimal

package images

// Available is false in the minimal build: logos are not converted, and the image route is not available.
const Available = false

// Convert is not available in the minimal build.
func Convert(raw []byte) ([]byte, error) {
	return nil, ErrUnavailable
}
