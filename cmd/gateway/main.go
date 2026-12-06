package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/internal/gateway"
)

func main() {
	directory := env("SUBMISSION_DIR", "data/submissions")
	if err := os.MkdirAll(directory, 0750); err != nil {
		log.Fatal(err)
	}

	client := &http.Client{Timeout: 8 * time.Second}
	server := &http.Server{
		Addr:              env("LISTEN_ADDR", ":8080"),
		Handler:           gateway.NewHandler(env("STORE_URL", "http://localhost:8081"), env("ANALYZE_URL", "http://localhost:8082"), directory, client),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("gateway listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
