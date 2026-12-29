package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/protect"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/techreport"
	"github.com/google/uuid"
)

const (
	guardTick   = time.Minute // how much a power cut can hide from the next check
	backupEvery = time.Hour
	backupLate  = 24 * time.Hour
	checkEvery  = 24 * time.Hour // while the program keeps running
)

// databaseGuard checks the database on start and exit, keeps the checkpoint of it up to date and makes
// the periodic backups (Despacho 8632/2014 3.1.2, 3.1.3). Its zero value does nothing until started.
type databaseGuard struct {
	mu          sync.Mutex
	checkpoint  *store.Checkpoint // nil: not started
	seenChanges int64             // store.DB.Changes when the checkpoint was written
	backedUp    int64             // the same for the last backup
	started     time.Time
	lastAttempt time.Time
	lastCheck   time.Time
	prefs       backupPrefs
	disk        diskProbe
	restart     func()
	stop, done  chan struct{}

	lastExternal atomic.Int64 // prefs.LastExternal, readable without mu
}

// backupPrefs belongs to the PC, not to the database: a restored database must not bring back an old folder.
type backupPrefs struct {
	SecondFolder string    `json:"second_folder,omitempty"`
	LastBackup   time.Time `json:"last_backup"`
	LastExternal time.Time `json:"last_external"` // last one on another disk
	LastError    string    `json:"last_error,omitempty"`
	SecondError  string    `json:"second_error,omitempty"`
}

// Files of the guard in the data folder, one set per database.
func guardFile(dbPath, dataDir, suffix string) string {
	base := filepath.Base(dbPath)
	return filepath.Join(dataDir, strings.TrimSuffix(base, filepath.Ext(base))+suffix)
}

const (
	checkpointSuffix = ".check"
	restoreSuffix    = ".restore.json"
	prefsSuffix      = ".backup.json"
)

// writeFileDurably replaces a file so that a power cut leaves the old or the new one.
func writeFileDurably(path string, data []byte) error {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(part, path)
}

type sealedFile struct {
	Data string `json:"data"`
	Wrap string `json:"wrap"`
}

func saveCheckpoint(path, dataDir string, c *store.Checkpoint) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var f sealedFile
	if f.Data, f.Wrap, err = protect.Seal(dataDir, raw); err != nil {
		return err
	}
	if raw, err = json.Marshal(f); err != nil {
		return err
	}
	return writeFileDurably(path, raw)
}

// loadCheckpoint returns nil when there is none or it cannot be read: either way nothing proves that the
// database is the one last used here.
func loadCheckpoint(path, dataDir string) *store.Checkpoint {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var f sealedFile
	var c store.Checkpoint
	if err == nil {
		err = json.Unmarshal(raw, &f)
	}
	if err == nil {
		raw, err = protect.Open(dataDir, f.Data, f.Wrap)
	}
	if err == nil {
		err = json.Unmarshal(raw, &c)
	}
	if err != nil {
		log.Printf("fiscal: database checkpoint unreadable: %v", err)
		return nil
	}
	return &c
}

func loadRestoreRequest(dbPath, dataDir string) (*store.RestoreRequest, error) {
	raw, err := os.ReadFile(guardFile(dbPath, dataDir, restoreSuffix))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r store.RestoreRequest
	return &r, json.Unmarshal(raw, &r)
}

// ApplyPendingRestore puts the backup chosen in Admin in place. Call it before the database is opened;
// StartDatabaseGuard then records it.
func ApplyPendingRestore(dbPath, dataDir string) error {
	r, err := loadRestoreRequest(dbPath, dataDir)
	if err != nil || r == nil {
		return err
	}
	if err = store.ApplyStagedRestore(dbPath); err != nil && store.DropStagedRestore(dbPath) {
		// The old database is untouched: go on with it rather than keep the store closed.
		log.Printf("fiscal: restore of %s given up: %v", r.File, err)
		return os.Remove(guardFile(dbPath, dataDir, restoreSuffix))
	}
	return err
}

// StartDatabaseGuard checks the database and starts the periodic work. restart closes and reopens the
// program part that uses the database.
func (s *FiscalService) StartDatabaseGuard(restart func()) error {
	g := &s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	request, err := loadRestoreRequest(s.db.Path, s.dataDir)
	if err != nil {
		return err
	}
	if raw, err := os.ReadFile(guardFile(s.db.Path, s.dataDir, prefsSuffix)); err == nil {
		if err := json.Unmarshal(raw, &g.prefs); err != nil {
			log.Printf("fiscal: backup settings unreadable: %v", err)
		}
	}
	g.lastExternal.Store(g.prefs.LastExternal.UnixNano())
	began := time.Now()
	c, _, err := s.db.CheckDatabase(loadCheckpoint(guardFile(s.db.Path, s.dataDir, checkpointSuffix), s.dataDir), request)
	if err != nil {
		return err
	}
	if d := time.Since(began); d > time.Second {
		log.Printf("fiscal: database checked in %s", d.Round(100*time.Millisecond))
	}
	g.checkpoint = c
	if err := s.rotateCheckpoint(); err != nil {
		return err
	}
	if request != nil {
		if err := os.Remove(guardFile(s.db.Path, s.dataDir, restoreSuffix)); err != nil {
			return err
		}
	}
	g.started, g.restart, g.backedUp = time.Now(), restart, -1
	g.lastAttempt, g.lastCheck = g.prefs.LastBackup, g.started
	g.stop, g.done = make(chan struct{}), make(chan struct{})
	s.db.SetStorageGate(s.storageGate)
	s.db.SetAnnulmentWatch(s.watchAnnulment)
	go func(stop, done chan struct{}) {
		defer close(done)
		if s.storageGate() != nil {
			s.guardOnce(time.Now()) // the drive may be there: do not keep the store waiting a minute
		}
		t := time.NewTicker(guardTick)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-t.C:
				s.guardOnce(now)
			}
		}
	}(g.stop, g.done)
	return nil
}

// StopDatabaseGuard makes the last backup and checkpoint before the database is closed.
func (s *FiscalService) StopDatabaseGuard() {
	g := &s.guard
	g.mu.Lock()
	stop, done := g.stop, g.done
	g.stop = nil
	g.mu.Unlock()
	if stop == nil {
		return
	}
	close(stop)
	<-done
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := s.extendCheckpoint(); err != nil {
		log.Printf("fiscal: checkpoint on exit: %v", err)
	}
	if s.unsavedChanges() {
		if _, err := s.backupLocked(store.BackupAuto); err != nil {
			log.Printf("fiscal: backup on exit: %v", err)
		}
	}
	g.checkpoint = nil
	s.db.SetStorageGate(nil)
	s.db.SetAnnulmentWatch(nil)
}

func (s *FiscalService) guardOnce(now time.Time) {
	g := &s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := s.extendCheckpoint(); err != nil {
		log.Printf("fiscal: checkpoint: %v", err)
	}
	if now.Sub(g.lastCheck) >= checkEvery {
		if _, err := s.checkLocked(now); err != nil {
			log.Printf("fiscal: daily check: %v", err)
		}
	}
	if s.backupDue(now) {
		if _, err := s.backupLocked(store.BackupAuto); err != nil {
			log.Printf("fiscal: backup: %v", err)
		}
	}
}

// The functions below need guard.mu.

func (s *FiscalService) unsavedChanges() bool {
	n, err := s.db.Changes()
	return err != nil || n != s.guard.backedUp
}

func (s *FiscalService) saveCheckpoint(c *store.Checkpoint) error {
	return saveCheckpoint(guardFile(s.db.Path, s.dataDir, checkpointSuffix), s.dataDir, c)
}

func (s *FiscalService) extendCheckpoint() error {
	n, err := s.db.Changes()
	if err != nil || n == s.guard.seenChanges {
		return err
	}
	if err := s.db.ExtendCheckpoint(s.guard.checkpoint); err != nil {
		return err
	}
	if err := s.saveCheckpoint(s.guard.checkpoint); err != nil {
		return err
	}
	s.guard.seenChanges = n
	return nil
}

// checkLocked does while running what the start does: compare the database with the checkpoint.
// nil: the guard is not started.
func (s *FiscalService) checkLocked(now time.Time) (*store.SeriesIntegrityReport, error) {
	g := &s.guard
	if g.checkpoint == nil {
		return nil, nil
	}
	g.lastCheck = now
	next, rep, err := s.db.CheckDatabase(g.checkpoint, nil)
	if err != nil {
		return nil, err
	}
	next.KeepAnnounced(g.checkpoint)
	if err := s.saveCheckpoint(next); err != nil {
		return nil, err
	}
	g.checkpoint = next
	g.seenChanges = -1 // documents may have been issued meanwhile
	return rep, nil
}

// watchAnnulment puts an annulment into the checkpoint before it is made, so that one made by another
// program is told apart, also after a power cut.
func (s *FiscalService) watchAnnulment(list []store.Annulment) (func(), error) {
	g := &s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checkpoint == nil {
		return func() {}, nil
	}
	if err := s.extendCheckpoint(); err != nil { // the series may be new
		return nil, err
	}
	g.checkpoint.AnnounceAnnulments(list)
	if err := s.saveCheckpoint(g.checkpoint); err != nil {
		return nil, err
	}
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.checkpoint == nil {
			return
		}
		err := s.db.SettleAnnulments(g.checkpoint, list)
		if err = errors.Join(err, s.saveCheckpoint(g.checkpoint)); err != nil {
			log.Printf("fiscal: checkpoint after annulling: %v", err) // still announced: no false alarm
		}
	}, nil
}

func (s *FiscalService) rotateCheckpoint() error {
	if err := s.db.RotateCheckpoint(s.guard.checkpoint, s.saveCheckpoint); err != nil {
		return fmt.Errorf("fiscal: checkpoint: %w", err)
	}
	n, err := s.db.Changes()
	s.guard.seenChanges = n
	return err
}

func (s *FiscalService) backup(kind string) (*store.BackupFile, error) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.backupLocked(kind)
}

func (s *FiscalService) backupLocked(kind string) (*store.BackupFile, error) {
	g := &s.guard
	if g.checkpoint == nil { // not started: a tool or a test
		return s.db.BackupFiscalDB(s.db.BackupDir(), kind)
	}
	g.lastAttempt = time.Now()
	before, err := s.db.Changes()
	if err != nil {
		return nil, err
	}
	f, err := s.writeBackup(kind)
	g.prefs.LastError = errText(err)
	if err != nil {
		s.savePrefs()
		return nil, err
	}
	g.prefs.LastBackup = f.At
	if err := s.db.PruneBackups(s.db.BackupDir(), time.Now()); err != nil {
		log.Printf("fiscal: old backups: %v", err)
	}
	s.savePrefs()
	if err := s.extendCheckpoint(); err != nil {
		return nil, err
	}
	after, err := s.db.Changes()
	if err != nil {
		return nil, err
	}
	if err := s.rotateCheckpoint(); err != nil {
		return nil, err
	}
	if after == before { // nobody wrote meanwhile: only the new nonce is not in the backup
		g.backedUp = g.seenChanges
	}
	return f, nil
}

func (s *FiscalService) savePrefs() {
	raw, err := json.Marshal(s.guard.prefs)
	if err == nil {
		err = writeFileDurably(guardFile(s.db.Path, s.dataDir, prefsSuffix), raw)
	}
	if err != nil {
		log.Printf("fiscal: backup settings: %v", err)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// SetSecondBackupFolder sets or clears ("") the folder every backup is copied to, and fills it at once.
func (s *FiscalService) SetSecondBackupFolder(folder, operatorID string) error {
	folder = strings.TrimSpace(folder)
	if folder != "" {
		folder = filepath.Clean(folder)
		if err := s.checkBackupFolder(folder); err != nil {
			return refusal.New(refusal.BackupFolderInvalid, "second backup folder: %v", err)
		}
	}
	s.guard.mu.Lock()
	s.guard.prefs.SecondFolder, s.guard.prefs.SecondError = folder, ""
	s.savePrefs()
	s.guard.mu.Unlock()
	detail, _ := json.Marshal(map[string]string{"folder": folder})
	_ = s.db.InsertAuditLog(operatorID, "BACKUP_FOLDER_SET", "sqlite", "", string(detail))
	if folder == "" {
		return nil
	}
	_, err := s.backup(store.BackupAuto)
	return err
}

func (s *FiscalService) checkBackupFolder(folder string) error {
	if !filepath.IsAbs(folder) {
		return errors.New("not a full path")
	}
	fi, err := os.Stat(folder)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("not a folder")
	}
	own, err := os.Stat(s.db.BackupDir())
	if err == nil && os.SameFile(fi, own) {
		return errors.New("the backups are already there")
	}
	probe, err := os.CreateTemp(folder, "fiscal-*.part")
	if err != nil {
		return err
	}
	return errors.Join(probe.Close(), os.Remove(probe.Name()))
}

// DatabaseNotice is what somebody has to act on; nil when there is nothing.
type DatabaseNotice struct {
	Events     []store.IntegrityEvent `json:"events,omitempty"`       // nobody has taken note yet
	Stopped    []string               `json:"stopped,omitempty"`      // series the check stopped
	Altered    bool                   `json:"altered,omitempty"`      // nothing is issued before the producer's report
	BackupLate bool                   `json:"backup_late,omitempty"`  // no good backup, or no copy in the second folder
	External   string                 `json:"external,omitempty"`     // why backups do not leave this disk
	DiskFreeMB *uint64                `json:"disk_free_mb,omitempty"` // only when it is getting full
	Refusing   bool                   `json:"refusing,omitempty"`     // nothing is issued before an external backup
}

func (s *FiscalService) databaseNotice() (*DatabaseNotice, error) {
	events, err := s.db.IntegrityEvents()
	if err != nil {
		return nil, err
	}
	series, err := s.db.ListSeries(s.storeID)
	if err != nil {
		return nil, err
	}
	open, err := s.db.OpenAlterations()
	if err != nil {
		return nil, err
	}
	n := &DatabaseNotice{BackupLate: s.backupIsLate(), Altered: len(open) > 0}
	var seen []string
	for _, e := range events {
		seen = append(seen, e.Detail.Seen...)
	}
	for _, e := range events {
		if e.Kind != store.EventSeen && e.Kind != store.EventReport && !slices.Contains(seen, e.ID) {
			n.Events = append(n.Events, e)
		}
	}
	for _, one := range series {
		if one.Stopped() {
			n.Stopped = append(n.Stopped, one.Code)
		}
	}
	s.storageNotice(n)
	if n.Events == nil && n.Stopped == nil && !n.Altered && !n.BackupLate && n.External == "" && n.DiskFreeMB == nil {
		return nil, nil
	}
	return n, nil
}

// storageNotice adds what is wrong with the disk and with the place of the backups.
func (s *FiscalService) storageNotice(n *DatabaseNotice) {
	g := &s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checkpoint == nil {
		return
	}
	n.External = s.externalProblem(g.prefs.SecondFolder)
	if level, free := s.diskState(); level != diskOK {
		mb := free >> 20
		n.DiskFreeMB, n.Refusing = &mb, s.storageGate() != nil
	}
}

func (s *FiscalService) backupIsLate() bool {
	g := &s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checkpoint == nil {
		return false
	}
	if g.prefs.LastError != "" || g.prefs.SecondError != "" {
		return true
	}
	now := time.Now()
	return now.Sub(g.started) > 10*time.Minute && now.Sub(g.prefs.LastBackup) > backupLate && s.unsavedChanges()
}

// Backups is the backup part of the settings page.
type Backups struct {
	Folder       string                 `json:"folder"`
	SecondFolder string                 `json:"second_folder"`
	LastBackup   *time.Time             `json:"last_backup"`
	LastError    string                 `json:"last_error,omitempty"`
	SecondError  string                 `json:"second_error,omitempty"`
	SecondSame   bool                   `json:"second_same_disk,omitempty"` // no external copy: it is on the disk of the database
	Files        []store.BackupFile     `json:"files"`
	Restores     int                    `json:"restores"` // backups put back, ever
	Events       []store.IntegrityEvent `json:"events"`
}

// ListBackups returns the backups that can be restored and the permanent record of the checks.
func (s *FiscalService) ListBackups() (*Backups, error) {
	s.guard.mu.Lock()
	p := s.guard.prefs
	s.guard.mu.Unlock()
	b := &Backups{Folder: s.db.BackupDir(), SecondFolder: p.SecondFolder, LastError: p.LastError, SecondError: p.SecondError,
		SecondSame: s.externalProblem(p.SecondFolder) == externalSameDisk}
	var err error
	if b.Files, err = s.db.ListBackups(b.Folder); err != nil {
		b.LastError = err.Error() // the second folder may still have them
	}
	if b.SecondFolder != "" {
		more, err := s.db.ListBackups(b.SecondFolder)
		if err != nil {
			b.SecondError = err.Error()
		}
		for _, f := range more {
			if !slices.ContainsFunc(b.Files, func(o store.BackupFile) bool { return o.Name == f.Name }) {
				b.Files = append(b.Files, f)
			}
		}
		slices.SortStableFunc(b.Files, func(x, y store.BackupFile) int { return y.At.Compare(x.At) })
	}
	if len(b.Files) > 0 { // newest first; also those made while upgrading
		b.LastBackup = &b.Files[0].At
	}
	if b.Events, err = s.db.IntegrityEvents(); err != nil {
		return nil, err
	}
	for _, e := range b.Events {
		if e.Kind == store.EventRestore || e.Kind == store.EventMoved {
			b.Restores++
		}
	}
	return b, nil
}

// MarkDatabaseEventsSeen takes the notice about these events away; the record stays.
func (s *FiscalService) MarkDatabaseEventsSeen(ids []string, operatorID string) error {
	return s.db.MarkIntegrityEventsSeen(ids, operatorID)
}

// Anomaly is the file about the open alterations a store sends to the producer. The program sends nothing.
func (s *FiscalService) Anomaly() (*techreport.Anomaly, error) {
	list, err := s.ListBackups()
	if err != nil {
		return nil, err
	}
	a, err := s.db.Anomaly(s.storeID, list.Files)
	if err != nil {
		return nil, err
	}
	a.ProgramVersion = software.Version()
	return a, nil
}

// ImportReport takes the producer's technical report and lets the store go on.
func (s *FiscalService) ImportReport(file []byte, operatorID string) error {
	if err := s.db.ImportReport(s.storeID, operatorID, file); err != nil {
		return err
	}
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	if s.guard.checkpoint == nil {
		return nil
	}
	return s.extendCheckpoint() // the report must survive a backup put back
}

// RestoreRequest is input for RestoreBackup. PIN is the operator's own, asked again.
type RestoreRequest struct {
	Name, Reason              string
	OperatorID, PIN, ClientIP string
}

// RestoreBackup is the ONLY restore entry: it checks the backup and restarts with it. The database in use
// is kept as a backup, and every series with documents must then be closed and replaced (2.5.1).
func (s *FiscalService) RestoreBackup(req RestoreRequest) error {
	reason, err := domain.ValidateStatusReason(req.Reason)
	if err != nil {
		return err
	}
	if err := s.db.VerifyOperatorPIN(s.storeID, req.OperatorID, req.PIN, req.ClientIP); err != nil {
		return err
	}
	list, err := s.ListBackups()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list.Files, func(f store.BackupFile) bool { return f.Name == req.Name })
	if i < 0 {
		return coded(ErrCodeNotFound, "no backup "+req.Name)
	}
	env, err := s.db.ATEnv()
	if err != nil {
		return err
	}
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	if s.guard.restart == nil || s.guard.stop == nil {
		return errors.New("fiscal: this program cannot restart itself")
	}
	if err := s.db.StageRestore(list.Files[i].Path, s.storeID, env); err != nil {
		return err
	}
	raw, _ := json.Marshal(store.RestoreRequest{ID: uuid.NewString(), File: req.Name, OperatorID: req.OperatorID, Reason: reason,
		At: time.Now().UTC().Format(time.RFC3339)})
	if err := writeFileDurably(guardFile(s.db.Path, s.dataDir, restoreSuffix), raw); err != nil {
		return err
	}
	restart := s.guard.restart
	time.AfterFunc(500*time.Millisecond, restart) // after the answer is out
	return nil
}
