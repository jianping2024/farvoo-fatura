package service

import (
	"errors"
	"log"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/diskinfo"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// At the limit of the disk an archive copy outside this PC must exist before anything else is issued
// (Despacho 8632/2014 3.2.10), and copies must not be kept with the original (DL 28/2019 art. 27.º 2).
// The laws name no sizes or hours: these are ours.
const (
	diskLow         = 2 << 30                     // warn, and write backups straight to the external folder
	diskLimit       = 100 << 20                   // no external copy, no new documents
	externalValid   = 24 * time.Hour              // how long an external copy counts
	externalRefresh = externalValid - 4*time.Hour // renew it before it stops counting
)

type diskLevel int

const (
	diskOK diskLevel = iota
	diskIsLow
	diskAtLimit
)

// Why backups do not leave this disk.
const (
	externalMissing  = "missing"   // no second folder
	externalSameDisk = "same_disk" // the second folder is on the disk of the database
)

// errDiskFull is a backup not made here because it would take the last space.
var errDiskFull = errors.New("fiscal: the disk is almost full and there is no external backup folder")

// diskProbe is diskinfo, or what a test puts in its place.
type diskProbe struct {
	free     func(dir string) (uint64, error)
	sameDisk func(a, b string) (bool, error)
}

// diskState is the ONLY reading of the room left. Unknown counts as enough: it must not stop a store.
func (s *FiscalService) diskState() (diskLevel, uint64) {
	probe := s.guard.disk.free
	if probe == nil {
		probe = diskinfo.Free
	}
	free, err := probe(s.db.Dir())
	switch {
	case err != nil:
		log.Printf("fiscal: disk space unknown: %v", err)
		return diskOK, 0
	case free < diskLimit:
		return diskAtLimit, free
	case free < diskLow:
		return diskIsLow, free
	}
	return diskOK, free
}

// externalProblem says why folder is no external one; empty when it is, or when it is not reachable now.
func (s *FiscalService) externalProblem(folder string) string {
	if folder == "" {
		return externalMissing
	}
	probe := s.guard.disk.sameDisk
	if probe == nil {
		probe = diskinfo.SameDisk
	}
	if same, err := probe(s.db.Dir(), folder); err == nil && same {
		return externalSameDisk
	}
	return ""
}

func (s *FiscalService) externalAge(now time.Time) time.Duration {
	return now.Sub(time.Unix(0, s.guard.lastExternal.Load()))
}

// storageGate refuses new documents at the limit without a recent external copy. It runs inside the
// transaction that issues, so it must not wait for guard.mu: a backup holds it while it reads the database.
func (s *FiscalService) storageGate() error {
	level, free := s.diskState()
	if level != diskAtLimit || s.externalAge(time.Now()) < externalValid {
		return nil
	}
	return refusal.New(refusal.StorageFull, "the disk of the invoicing computer is almost full (%d MB left): make a backup on another disk first", free>>20)
}

// backupDue needs guard.mu. At the limit the external copy is renewed even when nothing changed, and
// tried every minute: the drive may have been plugged in just now.
func (s *FiscalService) backupDue(now time.Time) bool {
	g := &s.guard
	if now.Sub(g.lastAttempt) >= backupEvery && s.unsavedChanges() {
		return true
	}
	level, _ := s.diskState()
	return level == diskAtLimit && s.externalProblem(g.prefs.SecondFolder) == "" && s.externalAge(now) >= externalRefresh
}

// writeBackup needs guard.mu. It makes one backup where there is room for it, and a second copy.
func (s *FiscalService) writeBackup(kind string) (*store.BackupFile, error) {
	p := &s.guard.prefs
	level, _ := s.diskState()
	external := s.externalProblem(p.SecondFolder) == ""
	if level != diskOK && external {
		f, err := s.db.BackupFiscalDB(p.SecondFolder, kind)
		s.secondFolderDone(err)
		if err == nil || level == diskAtLimit {
			return f, err
		}
		return s.db.BackupFiscalDB(s.db.BackupDir(), kind) // better on this disk than nowhere
	}
	if level == diskAtLimit {
		return nil, errDiskFull
	}
	f, err := s.db.BackupFiscalDB(s.db.BackupDir(), kind)
	if err != nil {
		return nil, err
	}
	p.SecondError = ""
	if p.SecondFolder != "" {
		s.secondFolderDone(s.db.CopyBackup(f, p.SecondFolder))
	}
	return f, nil
}

// secondFolderDone needs guard.mu. It records how writing a backup to the second folder went.
func (s *FiscalService) secondFolderDone(err error) {
	p := &s.guard.prefs
	if err == nil {
		if s.externalProblem(p.SecondFolder) == "" {
			p.LastExternal = time.Now()
			s.guard.lastExternal.Store(p.LastExternal.UnixNano())
		}
		err = s.db.PruneBackups(p.SecondFolder, time.Now())
	}
	p.SecondError = errText(err)
}
