package gateway

import (
	"bytes"
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"strings"
)

//go:embed docs/reports.html
var reportsHTML string

var reportsTemplate = template.Must(template.New("reports").Parse(reportsHTML))

type reportsView struct {
	Assignment string
	Queried    bool
	Error      string
	Rows       []submissionResult
}

func (g gateway) reportsPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	view := reportsView{
		Assignment: strings.TrimSpace(query.Get("assignment_id")),
		Queried:    query.Has("assignment_id"),
	}
	status := http.StatusOK
	if view.Queried {
		if !validField(view.Assignment, 120) {
			status = http.StatusBadRequest
			view.Error = "Введите ID задания длиной до 120 байт."
		} else {
			rows, source, err := g.collectReports(r.Context(), view.Assignment)
			switch {
			case err == nil:
				view.Rows = rows
			case source != "analyze":
				log.Printf("load submissions for report page: %v", err)
				status = http.StatusInternalServerError
				view.Error = "Не удалось загрузить сведения о сдачах."
			default:
				log.Printf("load reports for report page: %v", err)
				status = http.StatusBadGateway
				view.Error = "Сервис анализа сейчас недоступен. Попробуйте ещё раз."
				if backendTimedOut(err) {
					status = http.StatusGatewayTimeout
					view.Error = "Сервис анализа не успел ответить. Попробуйте ещё раз."
				}
			}
		}
	}

	var page bytes.Buffer
	if err := reportsTemplate.Execute(&page, view); err != nil {
		log.Printf("render reports page: %v", err)
		http.Error(w, "could not render reports page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = page.WriteTo(w)
}
