package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/internal/store"
)

func main() {
	directory := os.Getenv("ARTIFACT_DIR")
	if directory == "" {
		directory = "data/artifacts"
	}
	if err := os.MkdirAll(directory, 0750); err != nil {
		log.Fatal(err)
	}

	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = ":8081"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           store.NewHandler(directory),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("store listening on %s", address)
	log.Fatal(server.ListenAndServe())
}
