package service

import "time"

// FakeDisk replaces the reading of the real disk. Call it before anything that runs at the same time.
func (s *FiscalService) FakeDisk(free func(dir string) (uint64, error), sameDisk func(a, b string) (bool, error)) {
	s.guard.disk = diskProbe{free: free, sameDisk: sameDisk}
}

// GuardTick is what the program does every minute.
func (s *FiscalService) GuardTick(now time.Time) { s.guardOnce(now) }

// AgeExternal makes the last external backup older.
func (s *FiscalService) AgeExternal(d time.Duration) { s.guard.lastExternal.Add(-int64(d)) }
