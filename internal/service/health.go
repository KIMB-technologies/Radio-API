package service

import "context"

// Health runs the health checks and returns the result of each by name: nil if the check passes. The database
// is always checked. The image cache and its conversions are checked only if it is on (IMAGE_CACHE is a directory). Outside services
// are not checked, so an outage there does not make the app unhealthy.
func (s *Service) Health(ctx context.Context) map[string]error {
	results := map[string]error{"database": s.store.Ping(ctx)}
	if s.images.Enabled() {
		results["image_cache"] = s.images.Check()
		results["image_conversion"] = s.images.CheckConversions()
	}
	return results
}
