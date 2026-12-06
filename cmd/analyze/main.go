package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/internal/analyze"
)

func main() {
	directory := os.Getenv("REPORT_DIR")
	if directory == "" {
		directory = "data/reports"
	}
	if err := os.MkdirAll(directory, 0750); err != nil {
		log.Fatal(err)
	}

	storeURL := os.Getenv("STORE_URL")
	if storeURL == "" {
		storeURL = "http://localhost:8081"
	}
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = ":8082"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           analyze.NewHandler(storeURL, directory, &http.Client{Timeout: 5 * time.Second}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("analyze listening on %s", address)
	log.Fatal(server.ListenAndServe())
}
