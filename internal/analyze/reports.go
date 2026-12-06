package analyze

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	errReportNotFound = errors.New("report not found")
	errReportExists   = errors.New("report already exists")
)

type reportFiles struct {
	directory string
}

func (s reportFiles) create(report Report) error {
	file, err := os.CreateTemp(s.directory, ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encodeErr := json.NewEncoder(file).Encode(report)
	closeErr := file.Close()
	if err := errors.Join(encodeErr, closeErr); err != nil {
		return err
	}
	err = os.Link(file.Name(), filepath.Join(s.directory, report.SubmissionID+".json"))
	if errors.Is(err, os.ErrExist) {
		return errReportExists
	}
	return err
}

func (s reportFiles) get(id string) (Report, error) {
	data, err := os.ReadFile(filepath.Join(s.directory, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Report{}, errReportNotFound
	}
	if err != nil {
		return Report{}, err
	}
	var report Report
	err = json.Unmarshal(data, &report)
	return report, err
}

func (s reportFiles) list(assignmentID string) ([]Report, error) {
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return nil, err
	}
	reports := make([]Report, 0)
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || entry.IsDir() || !validID(id) {
			continue
		}
		report, err := s.get(id)
		if err != nil {
			return nil, err
		}
		if report.AssignmentID == assignmentID {
			reports = append(reports, report)
		}
	}
	slices.SortStableFunc(reports, func(a, b Report) int {
		return a.CheckedAt.Compare(b.CheckedAt)
	})
	return reports, nil
}
