package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshbuild/internal/analyze"
	"vyshbuild/internal/store"
)

type localTransport map[string]http.Handler

func (routes localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	handler, ok := routes[r.URL.Host]
	if !ok {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, errors.New("service unavailable")
	}
	if r.Body != nil {
		defer r.Body.Close()
	}
	recorder := httptest.NewRecorder()
	// Make the request behave like an incoming server request.
	incoming := r.Clone(r.Context())
	incoming.RequestURI = r.URL.RequestURI()
	incoming.Host = r.URL.Host
	handler.ServeHTTP(recorder, incoming)
	return recorder.Result(), nil
}

func TestSubmissionWorkflow(t *testing.T) {
	storeHandler := store.NewHandler(t.TempDir())
	routes := localTransport{"store": storeHandler}
	client := &http.Client{Transport: routes}
	analyzeHandler := analyze.NewHandler("http://store", t.TempDir(), client)
	routes["analyze"] = analyzeHandler
	directory := t.TempDir()
	handler := NewHandler("http://store", "http://analyze", directory, client)

	submit := func(t *testing.T, assignment, filename, contents string, want int) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		if err := form.WriteField("student_id", "student-1"); err != nil {
			t.Fatal(err)
		}
		if err := form.WriteField("assignment_id", assignment); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, contents); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/submissions", &buf)
		r.Header.Set("Content-Type", form.FormDataContentType())
		return checkResponse(t, handler, r, want)
	}

	readResult := func(t *testing.T, w *httptest.ResponseRecorder) submissionResult {
		t.Helper()
		var result submissionResult
		decodeResponse(t, w, &result)
		return result
	}

	success := readResult(t, submit(t, "ДЗ-3", "main.go", "package main", http.StatusCreated))
	if success.Report == nil || !success.Report.Success || success.Submission.StudentID != "student-1" {
		t.Fatalf("successful submission: %+v", success)
	}
	failed := readResult(t, submit(t, "ДЗ-3", "main.go", "", http.StatusCreated))
	if failed.Report == nil || failed.Report.Success || failed.Report.Status != "failed" {
		t.Fatalf("failed check: %+v", failed)
	}

	delete(routes, "store")
	var unavailable map[string]string
	decodeResponse(t, submit(t, "ДЗ-3", "main.go", "package main", http.StatusBadGateway), &unavailable)
	if unavailable["submission_id"] != "" || unavailable["error"] == "" {
		t.Fatalf("store outage response: %v", unavailable)
	}
	routes["store"] = storeHandler

	delete(routes, "analyze")
	var interrupted map[string]string
	decodeResponse(t, submit(t, "ДЗ-3", "main.go", "package main", http.StatusBadGateway), &interrupted)
	pendingID := interrupted["submission_id"]
	if pendingID == "" || interrupted["error"] == "" {
		t.Fatalf("analysis outage response: %v", interrupted)
	}
	summaryURL := "/assignments/%D0%94%D0%97-3/reports"
	checkResponse(t, handler, httptest.NewRequest("GET", summaryURL, nil), http.StatusBadGateway)
	pageURL := "/reports?assignment_id=%D0%94%D0%97-3"
	page := checkResponse(t, handler, httptest.NewRequest("GET", pageURL, nil), http.StatusBadGateway)
	if !strings.Contains(page.Body.String(), "Сервис анализа сейчас недоступен") {
		t.Fatal("report page did not explain the analysis service outage")
	}

	routes["analyze"] = analyzeHandler
	handler = NewHandler("http://store", "http://analyze", directory, client)

	var summary struct {
		Submissions []submissionResult `json:"submissions"`
	}
	decodeResponse(t, checkResponse(t, handler, httptest.NewRequest("GET", summaryURL, nil), http.StatusOK), &summary)
	if len(summary.Submissions) != 3 || summary.Submissions[2].Submission.ID != pendingID || summary.Submissions[2].Report != nil {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	checkResponse(t, handler, httptest.NewRequest("GET", "/reports", nil), http.StatusOK)
	checkResponse(t, handler, httptest.NewRequest("GET", "/reports?assignment_id=", nil), http.StatusBadRequest)
	page = checkResponse(t, handler, httptest.NewRequest("GET", pageURL, nil), http.StatusOK)
	for _, text := range []string{"student-1", "main.go", "Пройдено", "Не пройдено", "Отчёт ещё не готов", "Файл пуст"} {
		if !strings.Contains(page.Body.String(), text) {
			t.Errorf("report page does not contain %q", text)
		}
	}
	emptyPage := checkResponse(t, handler, httptest.NewRequest("GET", "/reports?assignment_id=%3Cb%3E", nil), http.StatusOK)
	if !strings.Contains(emptyPage.Body.String(), "«&lt;b&gt;» пока нет сдач") {
		t.Error("report page did not escape the assignment ID or render the empty state")
	}

	pendingURL := "/submissions/" + pendingID
	checkResponse(t, handler, httptest.NewRequest("GET", pendingURL+"/report", nil), http.StatusNotFound)
	for range 2 {
		result := readResult(t, checkResponse(t, handler, httptest.NewRequest("POST", pendingURL+"/analyze", nil), http.StatusOK))
		if result.Report == nil || !result.Report.Success {
			t.Fatalf("retry result: %+v", result)
		}
	}
	got := readResult(t, checkResponse(t, handler, httptest.NewRequest("GET", pendingURL+"/report", nil), http.StatusOK))
	if got.Report == nil || got.Report.SubmissionID != pendingID {
		t.Fatalf("stored report: %+v", got)
	}

	t.Run("upload limit with writable temporary directory", func(t *testing.T) {
		t.Setenv("TMPDIR", t.TempDir())
		atLimit := readResult(t, submit(t, "limits", "large.go", strings.Repeat("x", maxArtifactSize), http.StatusCreated))
		if atLimit.Submission.SizeBytes != maxArtifactSize || atLimit.Report == nil || !atLimit.Report.Success {
			t.Fatalf("file at upload limit: %+v", atLimit)
		}
		submit(t, "limits", "large.go", strings.Repeat("x", maxArtifactSize+1), http.StatusRequestEntityTooLarge)
	})

	t.Run("reserved assignment IDs", func(t *testing.T) {
		for _, id := range []string{".", "..", " . "} {
			var response map[string]string
			decodeResponse(t, submit(t, id, "main.go", "package main", http.StatusBadRequest), &response)
			if response["error"] != "assignment_id cannot be . or .." {
				t.Errorf("assignment %q: unexpected error %q", id, response["error"])
			}
		}
	})
}

func checkResponse(t *testing.T, handler http.Handler, r *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s: HTTP %d, want %d: %s", r.Method, r.URL.Path, w.Code, want, w.Body)
	}
	return w
}

func decodeResponse(t *testing.T, w *httptest.ResponseRecorder, value any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), value); err != nil {
		t.Fatalf("decode %q: %v", w.Body, err)
	}
}
