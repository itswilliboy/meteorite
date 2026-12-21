package routes

import (
	"encoding/json"
	"errors"
	"fmt"
	"img/utils"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	uploadChunkSize      = 50 << 20
	multipartSlack       = 1 << 20
	chunkedUploadTimeout = time.Hour
)

var uploadLimits = sync.OnceValues(func() (int64, int64) {
	return envMegabytes("MAX_UPLOAD_MB", 500), envMegabytes("MIN_FREE_DISK_MB", 5120)
})

func envMegabytes(key string, fallback int64) int64 {
	value, err := strconv.ParseInt(os.Getenv(key), 10, 64)
	if err != nil || value <= 0 {
		value = fallback
	}
	return value << 20
}

func maxUploadBytes() int64 {
	max, _ := uploadLimits()
	return max
}

func errUploadTooLarge() error {
	return utils.NewHTTPError(http.StatusRequestEntityTooLarge, fmt.Sprintf("File is too large (max %d MB).", maxUploadBytes()>>20))
}

func ensureDiskSpace(incoming int64) error {
	_, minFree := uploadLimits()

	var stat syscall.Statfs_t
	if err := syscall.Statfs(os.TempDir(), &stat); err != nil {
		log.Printf("Error checking free disk space: %v\n", err)
		return nil
	}

	free := int64(stat.Bavail) * int64(stat.Bsize)
	if free-2*incoming < minFree {
		return utils.NewHTTPError(http.StatusInsufficientStorage, "Not enough disk space on the server.")
	}
	return nil
}

type chunkedUpload struct {
	mu       sync.Mutex
	userID   int
	filename string
	folderID *string
	size     int64
	received int64
	path     string
	touched  time.Time
}

var (
	chunkedUploads   = map[string]*chunkedUpload{}
	chunkedUploadsMu sync.Mutex
)

func getChunkedUpload(r *http.Request) (string, *chunkedUpload, error) {
	id := chi.URLParam(r, "id")

	chunkedUploadsMu.Lock()
	upload, ok := chunkedUploads[id]
	chunkedUploadsMu.Unlock()

	if !ok || upload.userID != utils.GetUserID(r) {
		return "", nil, utils.NewHTTPError(http.StatusNotFound, "Upload not found.")
	}
	return id, upload, nil
}

func removeChunkedUpload(id string) {
	chunkedUploadsMu.Lock()
	upload, ok := chunkedUploads[id]
	delete(chunkedUploads, id)
	chunkedUploadsMu.Unlock()

	if ok {
		os.Remove(upload.path)
	}
}

type startUploadReceive struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	FolderID string `json:"folder_id"`
}

type startUploadResponse struct {
	ID        string `json:"id"`
	ChunkSize int64  `json:"chunk_size"`
}

func StartChunkedUpload(w http.ResponseWriter, r *http.Request) error {
	var body startUploadReceive
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Size <= 0 {
		return utils.NewHTTPError(http.StatusBadRequest, "Invalid upload.")
	}
	if body.Size > maxUploadBytes() {
		return errUploadTooLarge()
	}
	if err := ensureDiskSpace(body.Size); err != nil {
		return err
	}

	userID := utils.GetUserID(r)
	folderID, err := uploadFolder(r.Context(), body.FolderID, userID)
	if err != nil {
		return err
	}

	id, err := utils.GetID(16, false)
	if err != nil {
		return err
	}

	file, err := os.CreateTemp("", "chunked-*")
	if err != nil {
		return err
	}
	file.Close()

	chunkedUploadsMu.Lock()
	chunkedUploads[id] = &chunkedUpload{
		userID:   userID,
		filename: body.Filename,
		folderID: folderID,
		size:     body.Size,
		path:     file.Name(),
		touched:  time.Now(),
	}
	chunkedUploadsMu.Unlock()

	return utils.WriteJSONBody(w, utils.JSONResponse{
		Status: http.StatusOK,
		Data:   startUploadResponse{ID: id, ChunkSize: uploadChunkSize},
	})
}

func UploadChunk(w http.ResponseWriter, r *http.Request) error {
	_, upload, err := getChunkedUpload(r)
	if err != nil {
		return err
	}

	upload.mu.Lock()
	defer upload.mu.Unlock()

	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 || offset > upload.received {
		return utils.NewHTTPError(http.StatusConflict, "Unexpected chunk offset.")
	}

	file, err := os.OpenFile(upload.path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer file.Close()

	if err := file.Truncate(offset); err != nil {
		return err
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	upload.received = offset
	upload.touched = time.Now()

	limit := min(int64(uploadChunkSize), upload.size-offset)
	n, err := io.Copy(file, http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		file.Truncate(offset)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return utils.NewHTTPError(http.StatusRequestEntityTooLarge, "Chunk is larger than expected.")
		}
		return err
	}

	upload.received = offset + n
	upload.touched = time.Now()

	return utils.WriteJSONBody(w, utils.JSONResponse{
		Status: http.StatusOK,
		Data:   map[string]int64{"received": upload.received},
	})
}

func CompleteChunkedUpload(w http.ResponseWriter, r *http.Request) error {
	id, upload, err := getChunkedUpload(r)
	if err != nil {
		return err
	}

	upload.mu.Lock()
	defer upload.mu.Unlock()

	if upload.received != upload.size {
		return utils.NewHTTPError(http.StatusConflict, "Upload is incomplete.")
	}

	chunkedUploadsMu.Lock()
	delete(chunkedUploads, id)
	chunkedUploadsMu.Unlock()
	defer os.Remove(upload.path)

	var filename *string
	if upload.filename != "" {
		filename = &upload.filename
	}

	URL, err := processUpload(r.Context(), upload.userID, upload.path, filename, upload.folderID)
	if err != nil {
		return err
	}

	return utils.WriteJSONBody(w, utils.JSONResponse{
		Status: http.StatusOK,
		Data:   imageUploadResponse{URL},
	})
}

func CancelChunkedUpload(w http.ResponseWriter, r *http.Request) error {
	id, _, err := getChunkedUpload(r)
	if err != nil {
		return err
	}
	removeChunkedUpload(id)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func CleanupChunkedUploads() {
	for range time.Tick(10 * time.Minute) {
		var stale []string

		chunkedUploadsMu.Lock()
		for id, upload := range chunkedUploads {
			if upload.mu.TryLock() {
				if time.Since(upload.touched) > chunkedUploadTimeout {
					stale = append(stale, id)
				}
				upload.mu.Unlock()
			}
		}
		chunkedUploadsMu.Unlock()

		for _, id := range stale {
			removeChunkedUpload(id)
		}
	}
}
