package api

import "context"

// The listening state of podcast episodes lives in package playback, which the radio protocol layer
// shares. These methods forward to the tracker of the server.

// touch is called for every request of the radio state key; see playback.Tracker.Touch.
func (s *Server) touch(ctx context.Context, key int, keep string) {
	s.tracker.Touch(ctx, key, keep)
}

// startEpisode is called when an episode is played; see playback.Tracker.Start.
func (s *Server) startEpisode(ctx context.Context, key int, episodeURL string) error {
	return s.tracker.Start(ctx, key, episodeURL)
}

// forgetEpisode drops the started episode of key without reverting it; see playback.Tracker.Forget.
func (s *Server) forgetEpisode(key int) {
	s.tracker.Forget(key)
}
