// Package update looks on GitHub whether a newer release of the Go version of Radio-API exists.
//
// The PHP and the Go version share one repository, so its releases are told apart by the major version:
// v1 to v3 is the PHP version, v0 and v4 or higher is the Go version.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// ReleasesURL lists the releases of the repository, newest first. One page is enough: it holds the 100 newest
// releases of both versions. "releases/latest" cannot be used, it is always a release of the PHP version.
const ReleasesURL = "https://api.github.com/repos/KIMB-technologies/Radio-API/releases?per_page=100"

const (
	// firstCheck is how long the app runs before it asks for the first time, so restarts cause no requests.
	firstCheck = 24 * time.Hour
	// checkInterval is the time between two checks, retryInterval the time after a check that failed.
	checkInterval = 3 * 24 * time.Hour
	retryInterval = 24 * time.Hour

	checkTimeout = 30 * time.Second
	maxBody      = 5 << 20
)

// Status is the result of the last check that worked. The zero value means that there was none.
type Status struct {
	// Latest is the newest release, e.g. "v0.2.0", or empty if there was no check or no release.
	Latest string
	// Checked is when the releases were read.
	Checked time.Time
	// Available is true if Latest is newer than the running version. It is false for a development build,
	// whose version cannot be compared.
	Available bool
}

// Checker asks for the newest release and keeps the answer in memory. A nil Checker never has a result.
type Checker struct {
	client  *http.Client
	url     string
	current string
	now     func() time.Time

	mu     sync.Mutex
	status Status
}

// New returns a checker for the running version current. It sends no request before Run.
func New(client *http.Client, url, current string) *Checker {
	return &Checker{client: client, url: url, current: current, now: time.Now}
}

// Status returns the result of the last check that worked.
func (c *Checker) Status() Status {
	if c == nil {
		return Status{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Run checks after a day and then every three days, until ctx ends. A failed check keeps the last result.
func (c *Checker) Run(ctx context.Context) {
	timer := time.NewTimer(firstCheck)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		next := checkInterval
		if err := c.Check(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("update check: %v", err)
			next = retryInterval
		}
		timer.Reset(next)
	}
}

// Check reads the releases once and stores the result.
func (c *Checker) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	// GitHub refuses requests without a User-Agent. The version is not sent.
	resp, err := outbound.Fetch(ctx, c.client, http.MethodGet, c.url, http.Header{
		"Accept":     {"application/vnd.github+json"},
		"User-Agent": {"KIMB-technologies/Radio-API/Go"},
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the release list answered %s", resp.Status)
	}
	var releases []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&releases); err != nil {
		return fmt.Errorf("read the release list: %w", err)
	}

	status := Status{Latest: newest(releases), Checked: c.now()}
	if latest, ok := parse(status.Latest); ok {
		if current, ok := parse(c.current); ok {
			status.Available = latest.newerThan(current)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status = status
	return nil
}

// release holds the fields of a GitHub release that the check needs.
type release struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// newest returns the tag of the highest Go release, or "" if there is none. Every v0 release is marked as a
// prerelease on GitHub, so the mark only counts from v4 on.
func newest(releases []release) string {
	var tag string
	var best version
	for _, r := range releases {
		v, ok := parse(r.TagName)
		if !ok || !v.isGo() || r.Draft || (r.Prerelease && v[0] != 0) {
			continue
		}
		if tag == "" || v.newerThan(best) {
			tag, best = r.TagName, v
		}
	}
	return tag
}

// version is major, minor and patch.
type version [3]int

var versionPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// parse reads a release version vX.Y.Z. Every other form, such as v3.0.0-dev, is not a release.
func parse(tag string) (version, bool) {
	m := versionPattern.FindStringSubmatch(tag)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		v[i] = n
	}
	return v, true
}

// isGo reports whether the version belongs to the Go version of Radio-API.
func (v version) isGo() bool {
	return v[0] == 0 || v[0] >= 4
}

func (v version) newerThan(other version) bool {
	for i := range v {
		if v[i] != other[i] {
			return v[i] > other[i]
		}
	}
	return false
}
