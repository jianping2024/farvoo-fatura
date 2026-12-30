package service

import (
	"encoding/json"
	"fmt"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/store"
)

// BackupFiscalDB makes a backup somebody asked for (D6.3).
func (s *FiscalService) BackupFiscalDB(operatorID string) (*store.BackupFile, error) {
	f, err := s.backup(store.BackupManual)
	if err != nil {
		return nil, err
	}
	detail, _ := json.Marshal(map[string]any{"path": f.Path, "bytes": f.Size})
	_ = s.db.InsertAuditLog(operatorID, "fiscal_db_backup", "sqlite", f.Path, string(detail))
	return f, nil
}

// VerifySeriesIntegrity checks every stored document (D6.3), also against what it was before.
func (s *FiscalService) VerifySeriesIntegrity(blockOnFail, healOnPass bool, operatorID string) (*store.SeriesIntegrityReport, error) {
	s.guard.mu.Lock()
	rep, err := s.checkLocked(time.Now())
	s.guard.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if rep == nil || healOnPass {
		blocked := 0
		if rep != nil {
			blocked = rep.Blocked
		}
		if rep, err = s.db.VerifySeriesIntegrity(store.VerifySeriesIntegrityOptions{
			BlockOnFail: blockOnFail,
			HealOnPass:  healOnPass,
			OperatorID:  operatorID,
		}); err != nil {
			return nil, err
		}
		rep.Blocked += blocked
	}
	open, err := s.db.OpenAlterations()
	rep.Altered = len(open) > 0
	return rep, err
}

// PrepareMachineSwap gives up the signing key and then makes the last backup (D6.4). In that order the
// backup holds every document this PC will ever issue, so the new PC may go on with the same series.
func (s *FiscalService) PrepareMachineSwap(doBackup bool, operatorID string) (*store.BackupFile, error) {
	// An answer of AT on its way has to be in the backup; what is still open the new PC reports.
	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	if err := s.db.ClearLocalActivation(); err != nil {
		return nil, err
	}
	s.signer = nil
	if err := s.db.MarkHandover(); err != nil {
		return nil, err
	}
	f := &store.BackupFile{}
	if doBackup {
		var err error
		if f, err = s.BackupFiscalDB(operatorID); err != nil {
			return nil, fmt.Errorf("backup for the new PC (the signing key is already given up; try again): %w", err)
		}
	}
	detail, _ := json.Marshal(map[string]any{"backup_path": f.Path, "backup_bytes": f.Size})
	_ = s.db.InsertAuditLog(operatorID, "prepare_machine_swap", "installation", "", string(detail))
	return f, nil
}
