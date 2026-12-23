package api

import (
	"context"
	"log"
	"net/http"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
)

// healthTimeout is how long the health checks may take. The Docker healthcheck waits for them, so a stuck
// database makes the check fail instead of hanging.
const healthTimeout = 2 * time.Second

// GetVersion answers the version and the type of the build. It needs no login. latest and checked are null and
// update_available is false until the first update check, and always with UPDATE_CHECK off.
func (s *Server) GetVersion(w http.ResponseWriter, _ *http.Request) {
	info := buildinfo.Current()
	status := s.updates.Status()
	version := Version{
		Version:         info.Version,
		Build:           VersionBuild(buildinfo.Type),
		UpdateAvailable: status.Available,
		Development:     info.Development,
	}
	if status.Latest != "" {
		version.Latest = &status.Latest
	}
	if !status.Checked.IsZero() {
		checked := status.Checked.UTC()
		version.Checked = &checked
	}
	writeJSON(w, http.StatusOK, version)
}

// GetHealthz runs the health checks and answers 200 if all pass, 503 if one fails. It needs no login. The
// checks are in the service (Service.Health).
func (s *Server) GetHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()

	health := Health{Status: HealthStatusOk, Checks: map[string]HealthChecks{}}
	for name, err := range s.svc.Health(ctx) {
		health.Checks[name] = HealthChecksOk
		if err != nil {
			log.Printf("healthz: %s: %v", name, err)
			health.Checks[name] = HealthChecksError
			health.Status = HealthStatusError
		}
	}
	status := http.StatusOK
	if health.Status != HealthStatusOk {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, health)
}
