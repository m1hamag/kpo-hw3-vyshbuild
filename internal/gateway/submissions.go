package gateway

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type submission struct {
	ID           string    `json:"id"`
	StudentID    string    `json:"student_id"`
	AssignmentID string    `json:"assignment_id"`
	ArtifactID   string    `json:"artifact_id"`
	Filename     string    `json:"filename"`
	SizeBytes    int64     `json:"size_bytes"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

type submissionFiles struct {
	directory string
}

func (s submissionFiles) save(sub submission) error {
	file, err := os.CreateTemp(s.directory, ".submission-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	encodeErr := json.NewEncoder(file).Encode(sub)
	closeErr := file.Close()
	if err := errors.Join(encodeErr, closeErr); err != nil {
		return err
	}
	return os.Link(file.Name(), filepath.Join(s.directory, sub.ID+".json"))
}

func (s submissionFiles) get(id string) (submission, error) {
	data, err := os.ReadFile(filepath.Join(s.directory, id+".json"))
	if err != nil {
		return submission{}, err
	}

	var sub submission
	err = json.Unmarshal(data, &sub)
	return sub, err
}

func (s submissionFiles) list(assignment string) ([]submission, error) {
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return nil, err
	}

	items := make([]submission, 0)
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || entry.IsDir() || !validID(id) {
			continue
		}
		sub, err := s.get(id)
		if err != nil {
			return nil, err
		}
		if sub.AssignmentID == assignment {
			items = append(items, sub)
		}
	}
	slices.SortStableFunc(items, func(a, b submission) int {
		return a.SubmittedAt.Compare(b.SubmittedAt)
	})
	return items, nil
}
