package limit

import (
	"fmt"
	"math"
	"strconv"
)

// The factors of this build for the limits of the server and of a user, whole numbers from 1 to maxFactor. They are
// set by the linker, so that the admin of a big server can compile an app with higher limits (scripts/build.sh does
// it with SERVER_LIMIT_FACTOR and USER_LIMIT_FACTOR):
//
//	go build -ldflags "-X kimb-technologies.eu/radio-api/internal/utils/limit.serverLimitFactor=2" ./cmd/radio-api
//
// The linker sets only string variables with a constant value, and ignores a name it does not find. So a new name or
// place of them has to be changed in scripts/build.sh and docs/Development.md too.
var (
	serverLimitFactor = "1"
	userLimitFactor   = "1"
)

// maxFactor is the largest factor. It only catches mistakes.
const maxFactor = 100

var (
	serverFactor = mustParseFactor("serverLimitFactor", serverLimitFactor)
	userFactor   = mustParseFactor("userLimitFactor", userLimitFactor)
)

// Server returns n, a limit for all users and radios together, times the server factor of this build.
func Server(n int) int {
	return scale(n, serverFactor)
}

// User returns n, a limit for one user or one radio, times the user factor of this build.
func User(n int) int {
	return scale(n, userFactor)
}

// Factors returns the server and the user factor of this build.
func Factors() (server, user int) {
	return serverFactor, userFactor
}

// scale returns n times factor, or the largest int if that is too large for a 32-bit build.
func scale(n, factor int) int {
	return int(min(int64(n)*int64(factor), math.MaxInt))
}

func parseFactor(name, value string) (int, error) {
	f, err := strconv.Atoi(value)
	if err != nil || f < 1 || f > maxFactor {
		return 0, fmt.Errorf("this build has the %s %q, it must be a whole number from 1 to %d", name, value, maxFactor)
	}
	return f, nil
}

// mustParseFactor is parseFactor for the values of the linker. A wrong one is a mistake of the build, so the app
// does not start.
func mustParseFactor(name, value string) int {
	f, err := parseFactor(name, value)
	if err != nil {
		panic(err)
	}
	return f
}
