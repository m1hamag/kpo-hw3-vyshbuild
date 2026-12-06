package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

const maxArtifactSize = 16 << 20

type store struct {
	directory string
}

func NewHandler(directory string) http.Handler {
	s := store{directory: directory}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /artifacts", s.create)
	mux.HandleFunc("GET /artifacts/{id}", s.download)
	return mux
}

func (s store) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxArtifactSize)
	file, err := os.CreateTemp(s.directory, ".upload-*")
	if err != nil {
		storageError(w, err)
		return
	}
	defer os.Remove(file.Name())

	size, copyErr := io.Copy(file, r.Body)
	closeErr := file.Close()
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(copyErr, &tooLarge):
		http.Error(w, "artifact exceeds 16 MiB", http.StatusRequestEntityTooLarge)
		return
	case copyErr != nil:
		var writeErr *os.PathError
		if errors.As(copyErr, &writeErr) {
			storageError(w, copyErr)
		} else {
			http.Error(w, "could not read artifact", http.StatusBadRequest)
		}
		return
	case closeErr != nil:
		storageError(w, closeErr)
		return
	}

	var randomID [16]byte
	_, _ = rand.Read(randomID[:])
	id := hex.EncodeToString(randomID[:])
	if err := os.Rename(file.Name(), filepath.Join(s.directory, id)); err != nil {
		storageError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", "/artifacts/"+id)
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(struct {
		ID        string `json:"id"`
		SizeBytes int64  `json:"size_bytes"`
	}{ID: id, SizeBytes: size}); err != nil {
		log.Printf("write artifact response: %v", err)
	}
}

func (s store) download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		http.NotFound(w, r)
		return
	}

	file, err := os.Open(filepath.Join(s.directory, id))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		storageError(w, err)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		storageError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	http.ServeContent(w, r, id, info.ModTime(), file)
}

func storageError(w http.ResponseWriter, err error) {
	log.Printf("artifact storage: %v", err)
	http.Error(w, "artifact storage error", http.StatusInternalServerError)
}
