package workspace

import "github.com/rainchan/webmux/internal/statefile"

func Inspect(dir string) error {
	_, err := statefile.ReadSnapshot[registry](dir, statefile.Repositories, validateRegistry)
	return err
}
func InspectGitOperations(dir string) error {
	_, err := statefile.ReadSnapshot[gitOperationLedger](dir, statefile.GitOperations, validateOperationLedger)
	return err
}
func InspectGitTaskBaselines(dir string) error {
	_, err := statefile.ReadSnapshot[taskBaselineStore](dir, statefile.GitTaskBaselines, validateTaskBaselineStore)
	return err
}
func InspectGitWorkbenchState(dir string) error {
	_, err := statefile.ReadSnapshot[gitWorkbenchStateStore](dir, statefile.GitWorkbenchState, validateGitWorkbenchStateStore)
	return err
}
func InspectGitShelf(dir string) error {
	_, err := statefile.ReadSnapshot[gitShelfLedger](dir, statefile.GitShelf, validateGitShelf)
	return err
}
func InspectGitChangelists(dir string) error {
	_, err := statefile.ReadSnapshot[changelistLedger](dir, statefile.GitChangelists, validateChangelists)
	return err
}
func (s *Service) StorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.store.Err()
}
func (s *Service) OperationsStorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.opsStore.Err()
}
func (s *Service) TaskBaselinesStorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.baselinesStore.Err()
}
func (s *Service) WorkbenchStateStorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.collabStore.Err()
}

// InspectProjects validates the project catalog without opening its lifetime lock.
func InspectProjects(dir string) error {
	_, err := statefile.ReadSnapshot[projectRegistry](dir, statefile.Projects, validateProjects)
	return err
}

// InspectProjectClones validates persisted clone operations without acquiring the service lock.
func InspectProjectClones(dir string) error {
	_, err := statefile.ReadSnapshot[projectCloneRegistry](dir, statefile.ProjectClones, validateProjectClones)
	return err
}
