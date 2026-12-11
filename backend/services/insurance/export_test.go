package insurance

import "time"

// SetNowFuncForTest overrides the clock used by Service during unit tests without exposing it to Wails bindings.
func (s *Service) SetNowFuncForTest(fn func() time.Time) {
	s.nowFunc = fn
}
