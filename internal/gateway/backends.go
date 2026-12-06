package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type artifact struct {
	ID        string `json:"id"`
	SizeBytes int64  `json:"size_bytes"`
}

type report struct {
	SubmissionID string    `json:"submission_id"`
	AssignmentID string    `json:"assignment_id"`
	ArtifactID   string    `json:"artifact_id"`
	Filename     string    `json:"filename"`
	Status       string    `json:"status"`
	Success      bool      `json:"success"`
	Details      string    `json:"details"`
	CheckedAt    time.Time `json:"checked_at"`
}

type storeClient struct {
	baseURL string
	client  *http.Client
}

func (s storeClient) save(ctx context.Context, file io.Reader, size int64) (artifact, error) {
	var saved artifact
	err := exchange(ctx, s.client, http.MethodPost, s.baseURL+"/artifacts",
		"application/octet-stream", file, size, &saved)
	if err == nil && (!validID(saved.ID) || saved.SizeBytes != size) {
		err = fmt.Errorf("store returned an invalid artifact")
	}
	return saved, err
}

type analyzeClient struct {
	baseURL string
	client  *http.Client
}

func (a analyzeClient) run(ctx context.Context, sub submission) (report, error) {
	request := struct {
		SubmissionID string `json:"submission_id"`
		AssignmentID string `json:"assignment_id"`
		ArtifactID   string `json:"artifact_id"`
		Filename     string `json:"filename"`
	}{sub.ID, sub.AssignmentID, sub.ArtifactID, sub.Filename}

	data, err := json.Marshal(request)
	if err != nil {
		return report{}, err
	}

	var checked report
	err = exchange(ctx, a.client, http.MethodPost, a.baseURL+"/reports",
		"application/json", bytes.NewReader(data), int64(len(data)), &checked)
	if err == nil && checked.SubmissionID != sub.ID {
		err = fmt.Errorf("analyze returned a report for a different submission")
	}
	return checked, err
}

func (a analyzeClient) get(ctx context.Context, id string) (report, error) {
	var checked report
	err := exchange(ctx, a.client, http.MethodGet, a.baseURL+"/reports/"+id, "", nil, 0, &checked)
	return checked, err
}

func (a analyzeClient) list(ctx context.Context, assignment string) ([]report, error) {
	var reports []report
	endpoint := a.baseURL + "/reports?" + url.Values{"assignment_id": {assignment}}.Encode()
	err := exchange(ctx, a.client, http.MethodGet, endpoint, "", nil, 0, &reports)
	return reports, err
}

type backendStatus int

func (s backendStatus) Error() string {
	return fmt.Sprintf("backend returned HTTP %d", s)
}

func exchange(ctx context.Context, client *http.Client, method, endpoint, contentType string, body io.Reader, size int64, out any) error {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", contentType)
		if size == 0 {
			request.Body = http.NoBody
		}
		request.ContentLength = size
	}

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		return backendStatus(response.StatusCode)
	}

	decoder := json.NewDecoder(io.LimitReader(response.Body, 32<<20))
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode backend response: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("backend returned unexpected data after JSON response")
	}
	return nil
}

func backendURL(address string) string {
	return strings.TrimRight(address, "/")
}
