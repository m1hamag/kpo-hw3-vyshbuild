package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const maxArtifactSize = 16 << 20

type gateway struct {
	store       storeClient
	analyze     analyzeClient
	submissions submissionFiles
}

type submissionResult struct {
	Submission submission `json:"submission"`
	Report     *report    `json:"report"`
}

func NewHandler(storeURL, analyzeURL, directory string, client *http.Client) http.Handler {
	g := gateway{
		store:       storeClient{baseURL: backendURL(storeURL), client: client},
		analyze:     analyzeClient{baseURL: backendURL(analyzeURL), client: client},
		submissions: submissionFiles{directory: directory},
	}
	mux := http.NewServeMux()
	serveDocs(mux)
	mux.HandleFunc("POST /submissions", g.submit)
	mux.HandleFunc("POST /submissions/{id}/analyze", g.retryAnalysis)
	mux.HandleFunc("GET /submissions/{id}/report", g.getReport)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", g.assignmentReports)
	mux.HandleFunc("GET /reports", g.reportsPage)
	return mux
}

func (g gateway) submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxArtifactSize+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, http.StatusRequestEntityTooLarge, "upload exceeds 16 MiB", "")
		} else {
			fail(w, http.StatusBadRequest, "expected a multipart upload", "")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()

	student, studentOK := formID(r.MultipartForm.Value["student_id"])
	assignment, assignmentOK := formID(r.MultipartForm.Value["assignment_id"])
	files := r.MultipartForm.File["file"]
	if !studentOK || !assignmentOK || len(files) != 1 || !validField(files[0].Filename, 255) {
		fail(w, http.StatusBadRequest, "provide student_id, assignment_id and one named file", "")
		return
	}
	if assignment == "." || assignment == ".." {
		fail(w, http.StatusBadRequest, "assignment_id cannot be . or ..", "")
		return
	}
	header := files[0]
	if header.Size > maxArtifactSize {
		fail(w, http.StatusRequestEntityTooLarge, "upload exceeds 16 MiB", "")
		return
	}
	file, err := header.Open()
	if err != nil {
		internalError(w, err)
		return
	}
	defer file.Close()

	saved, err := g.store.save(r.Context(), file, header.Size)
	if err != nil {
		backendError(w, "store", err, "")
		return
	}

	var randomID [16]byte
	_, _ = rand.Read(randomID[:])
	sub := submission{
		ID: hex.EncodeToString(randomID[:]), StudentID: student, AssignmentID: assignment,
		ArtifactID: saved.ID, Filename: header.Filename, SizeBytes: saved.SizeBytes, SubmittedAt: time.Now().UTC(),
	}
	if err := g.submissions.save(sub); err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Location", "/submissions/"+sub.ID+"/report")
	g.runAnalysis(w, r, sub, http.StatusCreated)
}

func (g gateway) retryAnalysis(w http.ResponseWriter, r *http.Request) {
	if sub, ok := g.findSubmission(w, r); ok {
		g.runAnalysis(w, r, sub, http.StatusOK)
	}
}

func (g gateway) runAnalysis(w http.ResponseWriter, r *http.Request, sub submission, status int) {
	checked, err := g.analyze.run(r.Context(), sub)
	if err != nil {
		backendError(w, "analyze", err, sub.ID)
		return
	}
	writeJSON(w, status, submissionResult{Submission: sub, Report: &checked})
}

func (g gateway) getReport(w http.ResponseWriter, r *http.Request) {
	sub, ok := g.findSubmission(w, r)
	if !ok {
		return
	}
	checked, err := g.analyze.get(r.Context(), sub.ID)
	switch {
	case errors.Is(err, backendStatus(http.StatusNotFound)):
		fail(w, http.StatusNotFound, "analysis report is not available yet", sub.ID)
	case err != nil:
		backendError(w, "analyze", err, sub.ID)
	default:
		writeJSON(w, http.StatusOK, submissionResult{Submission: sub, Report: &checked})
	}
}

func (g gateway) assignmentReports(w http.ResponseWriter, r *http.Request) {
	assignment := r.PathValue("assignment_id")
	if !validField(assignment, 120) {
		fail(w, http.StatusBadRequest, "invalid assignment_id", "")
		return
	}
	items, source, err := g.collectReports(r.Context(), assignment)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, struct {
			AssignmentID string             `json:"assignment_id"`
			Submissions  []submissionResult `json:"submissions"`
		}{assignment, items})
	case source == "analyze":
		backendError(w, source, err, "")
	default:
		internalError(w, err)
	}
}

func (g gateway) collectReports(ctx context.Context, assignment string) ([]submissionResult, string, error) {
	submissions, err := g.submissions.list(assignment)
	if err != nil {
		return nil, "gateway", err
	}
	reports, err := g.analyze.list(ctx, assignment)
	if err != nil {
		return nil, "analyze", err
	}
	byID := make(map[string]*report, len(reports))
	for i := range reports {
		byID[reports[i].SubmissionID] = &reports[i]
	}
	items := make([]submissionResult, 0, len(submissions))
	for _, sub := range submissions {
		items = append(items, submissionResult{Submission: sub, Report: byID[sub.ID]})
	}
	return items, "", nil
}

func (g gateway) findSubmission(w http.ResponseWriter, r *http.Request) (submission, bool) {
	id := r.PathValue("id")
	if !validID(id) {
		fail(w, http.StatusNotFound, "submission not found", "")
		return submission{}, false
	}
	sub, err := g.submissions.get(id)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "submission not found", "")
		return submission{}, false
	}
	if err != nil {
		internalError(w, err)
		return submission{}, false
	}
	return sub, true
}

func formID(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	id := strings.TrimSpace(values[0])
	return id, validField(id, 120)
}

func validField(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && strings.TrimSpace(value) == value && len(value) <= limit && utf8.ValidString(value)
}

func validID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

func backendError(w http.ResponseWriter, service string, err error, id string) {
	log.Printf("%s request failed: %v", service, err)
	if backendTimedOut(err) {
		fail(w, http.StatusGatewayTimeout, service+" timed out", id)
		return
	}
	fail(w, http.StatusBadGateway, service+" unavailable or returned an error", id)
}

func backendTimedOut(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, backendStatus(http.StatusGatewayTimeout))
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("gateway storage: %v", err)
	fail(w, http.StatusInternalServerError, "could not save or load submission", "")
}

func fail(w http.ResponseWriter, status int, message, id string) {
	writeJSON(w, status, struct {
		Error        string `json:"error"`
		SubmissionID string `json:"submission_id,omitempty"`
	}{message, id})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write gateway response: %v", err)
	}
}
