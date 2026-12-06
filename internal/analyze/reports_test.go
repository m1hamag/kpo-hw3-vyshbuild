package analyze

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConcurrentReportCreationKeepsFirstResult(t *testing.T) {
	directory := t.TempDir()
	files := reportFiles{directory: directory}
	submission := Request{
		SubmissionID: strings.Repeat("a", 32),
		AssignmentID: "hw3",
		ArtifactID:   strings.Repeat("b", 32),
		Filename:     "main.go",
	}
	first := Report{
		Request: submission, Status: "passed", Success: true,
		Details: "first check", CheckedAt: time.Unix(100, 0).UTC(),
	}
	second := first
	second.Details = "second check"
	second.CheckedAt = first.CheckedAt.Add(time.Second)

	type result struct {
		report Report
		err    error
	}

	start := make(chan struct{})
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for _, report := range []Report{first, second} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			results <- result{report: report, err: files.create(report)}
		}()
	}
	close(start)
	workers.Wait()
	close(results)

	var winner Report
	var created, duplicates int
	for result := range results {
		switch {
		case result.err == nil:
			created++
			winner = result.report
		case errors.Is(result.err, errReportExists):
			duplicates++
		default:
			t.Fatal(result.err)
		}
	}
	if created != 1 || duplicates != 1 {
		t.Fatalf("created %d reports, got %d duplicate results", created, duplicates)
	}

	reopened := reportFiles{directory: directory}
	got, err := reopened.get(submission.SubmissionID)
	if err != nil || got != winner {
		t.Fatalf("stored report = %+v, error = %v, want %+v", got, err, winner)
	}
}
