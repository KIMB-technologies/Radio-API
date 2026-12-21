package emulator

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
)

// The forms the server accepts for an identity (see service.ValidMAC and service.ValidRID). They are
// copied here, so the emulator does not import the server packages.
var (
	macPattern = regexp.MustCompile(`^[0-9a-f]{28,40}$`)
	ridPattern = regexp.MustCompile(`^[0-9A-Z]{10,20}$`)
)

// ValidMAC reports whether s has the form of an XML radio's MAC.
func ValidMAC(s string) bool { return macPattern.MatchString(s) }

// ValidRID reports whether s has the form of a JSON radio's R-ID.
func ValidRID(s string) bool { return ridPattern.MatchString(s) }

// Identity is what the emulator presents as a radio. An XML radio identifies by its MAC, a JSON radio by
// its R-ID. The server registers an unknown identity on first contact, so the identity is kept between runs.
type Identity struct {
	MAC string `json:"mac"`
	RID string `json:"rid"`
}

// NewIdentity returns a new random identity.
func NewIdentity() (Identity, error) {
	mac := make([]byte, 16)
	if _, err := rand.Read(mac); err != nil {
		return Identity{}, err
	}
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	rid := make([]byte, 20)
	for i := range rid {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return Identity{}, err
		}
		rid[i] = alphabet[n.Int64()]
	}
	return Identity{MAC: hex.EncodeToString(mac), RID: string(rid)}, nil
}

// DefaultIdentityPath is the file the identity is stored in, in the user config directory.
func DefaultIdentityPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "eu.kimb-technologies.radio-api.emulator", "identity.json"), nil
}

// LoadIdentity reads the identity at path. If there is no file, a new identity is created and stored there.
// created reports whether it was created.
func LoadIdentity(path string) (id Identity, created bool, err error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		id, err = NewIdentity()
		if err != nil {
			return Identity{}, false, err
		}
		if err := saveIdentity(path, id); err != nil {
			return Identity{}, false, err
		}
		return id, true, nil
	}
	if err != nil {
		return Identity{}, false, err
	}
	if err := json.Unmarshal(raw, &id); err != nil {
		return Identity{}, false, fmt.Errorf("identity file %s: %w", path, err)
	}
	if !ValidMAC(id.MAC) || !ValidRID(id.RID) {
		return Identity{}, false, fmt.Errorf("identity file %s has an invalid mac or rid; delete it to get a new one", path)
	}
	return id, false, nil
}

// saveIdentity writes the identity to path, creating its directory. The file is only readable by its owner.
func saveIdentity(path string, id Identity) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

// Override returns id with mac and rid replaced where they are not empty. The override is not stored.
func (id Identity) Override(mac, rid string) (Identity, error) {
	if mac != "" {
		if !ValidMAC(mac) {
			return id, fmt.Errorf("-mac %q is not a valid MAC (28 to 40 lowercase hex digits)", mac)
		}
		id.MAC = mac
	}
	if rid != "" {
		if !ValidRID(rid) {
			return id, fmt.Errorf("-rid %q is not a valid R-ID (10 to 20 upper case letters and digits)", rid)
		}
		id.RID = rid
	}
	return id, nil
}
