package analyze

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

const maxArtifactSize = 16 << 20

type Request struct {
	SubmissionID string `json:"submission_id"`
	AssignmentID string `json:"assignment_id"`
	ArtifactID   string `json:"artifact_id"`
	Filename     string `json:"filename"`
}

type Report struct {
	Request
	Status    string    `json:"status"`
	Success   bool      `json:"success"`
	Details   string    `json:"details"`
	CheckedAt time.Time `json:"checked_at"`
}

type service struct {
	storeURL string
	client   *http.Client
	reports  reportFiles
}

func NewHandler(storeURL, directory string, client *http.Client) http.Handler {
	s := service{storeURL: strings.TrimRight(storeURL, "/"), client: client, reports: reportFiles{directory: directory}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /reports", s.analyze)
	mux.HandleFunc("GET /reports/{id}", s.get)
	mux.HandleFunc("GET /reports", s.list)
	return mux
}

func (s service) analyze(w http.ResponseWriter, r *http.Request) {
	var input Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF ||
		!validID(input.SubmissionID) || !validID(input.ArtifactID) ||
		strings.TrimSpace(input.AssignmentID) == "" || strings.TrimSpace(input.Filename) == "" {
		fail(w, http.StatusBadRequest, "invalid analysis request")
		return
	}

	report, err := s.reports.get(input.SubmissionID)
	if err == nil {
		respondForRequest(w, input, report, http.StatusOK)
		return
	}
	if !errors.Is(err, errReportNotFound) {
		internalError(w, err)
		return
	}

	contents, err := s.fetchArtifact(r.Context(), input.ArtifactID)
	if err != nil {
		log.Printf("fetch artifact %s: %v", input.ArtifactID, err)
		if errors.Is(err, context.DeadlineExceeded) {
			fail(w, http.StatusGatewayTimeout, "artifact store timed out")
		} else {
			fail(w, http.StatusBadGateway, "could not fetch artifact from store")
		}
		return
	}

	success, details := check(input.Filename, contents)
	report = Report{Request: input, Status: "failed", Success: success, Details: details, CheckedAt: time.Now().UTC()}
	if success {
		report.Status = "passed"
	}

	err = s.reports.create(report)
	if errors.Is(err, errReportExists) {
		report, err = s.reports.get(input.SubmissionID)
		if err == nil {
			respondForRequest(w, input, report, http.StatusOK)
			return
		}
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respondForRequest(w, input, report, http.StatusCreated)
}

func (s service) fetchArtifact(ctx context.Context, id string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.storeURL+"/artifacts/"+id, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("store returned HTTP %d", response.StatusCode)
	}
	contents, err := io.ReadAll(io.LimitReader(response.Body, maxArtifactSize+1))
	if err != nil {
		return nil, err
	}
	if len(contents) > maxArtifactSize {
		return nil, errors.New("artifact exceeds 16 MiB")
	}
	return contents, nil
}

func (s service) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(id) {
		fail(w, http.StatusNotFound, "report not found")
		return
	}
	report, err := s.reports.get(id)
	switch {
	case errors.Is(err, errReportNotFound):
		fail(w, http.StatusNotFound, "report not found")
	case err != nil:
		internalError(w, err)
	default:
		writeJSON(w, http.StatusOK, report)
	}
}

func (s service) list(w http.ResponseWriter, r *http.Request) {
	assignment := r.URL.Query().Get("assignment_id")
	if strings.TrimSpace(assignment) == "" {
		fail(w, http.StatusBadRequest, "assignment_id is required")
		return
	}
	reports, err := s.reports.list(assignment)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reports)
}

func validID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

func respondForRequest(w http.ResponseWriter, input Request, report Report, status int) {
	if report.Request != input {
		fail(w, http.StatusConflict, "report already exists for a different submission payload")
		return
	}
	writeJSON(w, status, report)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write analysis response: %v", err)
	}
}

func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("report storage: %v", err)
	fail(w, http.StatusInternalServerError, "report storage error")
}
