package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"img/utils"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
)

type imageUploadResponse struct {
	URL string `json:"url"`
}

type mediaMetadata struct {
	Width, Height, DurationMs, Bitrate, SampleRate, Channels *int
	Codec                                                    *string
	Framerate                                                *float64
	CoverArt                                                 []byte
}

func extractMediaMetadata(path string, category string) mediaMetadata {
	var meta mediaMetadata

	switch category {
	case "image":
		if f, err := os.Open(path); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil {
				w, h := cfg.Width, cfg.Height
				meta.Width, meta.Height = &w, &h
			}
			f.Close()
		}
	case "video", "audio":
		if m, err := utils.ProbeMediaFile(path); err == nil {
			if m.Width > 0 {
				meta.Width = &m.Width
			}
			if m.Height > 0 {
				meta.Height = &m.Height
			}
			if m.DurationMs > 0 {
				meta.DurationMs = &m.DurationMs
			}
			if m.Bitrate > 0 {
				meta.Bitrate = &m.Bitrate
			}
			if m.Codec != "" {
				meta.Codec = &m.Codec
			}
			if m.Framerate > 0 {
				meta.Framerate = &m.Framerate
			}
			if m.SampleRate > 0 {
				meta.SampleRate = &m.SampleRate
			}
			if m.Channels > 0 {
				meta.Channels = &m.Channels
			}
		} else {
			log.Printf("Error probing media: %v\n", err)
		}

		if category == "audio" {
			if art, err := utils.ExtractCoverArtFile(path); err == nil {
				meta.CoverArt = art
			}
		}
	}

	return meta
}

func ImageUpload(w http.ResponseWriter, r *http.Request) error {
	if r.ContentLength > maxUploadBytes()+multipartSlack {
		return errUploadTooLarge()
	}
	if err := ensureDiskSpace(r.ContentLength); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes()+multipartSlack)

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errUploadTooLarge()
		}
		log.Printf("Error while parsing upload: %v\n", err)
		utils.WriteCodeError(w, http.StatusBadRequest)
		return nil
	}
	defer r.MultipartForm.RemoveAll()

	file, header, err := r.FormFile("file")
	if err != nil {
		log.Printf("Error while retrieving file: %v\n", err)
		utils.WriteCodeError(w, http.StatusBadRequest)
		return nil
	}
	defer file.Close()

	if header.Size > maxUploadBytes() {
		return errUploadTooLarge()
	}

	userID := utils.GetUserID(r)
	folderID, err := uploadFolder(r.Context(), r.FormValue("folder_id"), userID)
	if err != nil {
		return err
	}

	var filename *string
	if header.Filename != "" {
		name := header.Filename
		filename = &name
	}

	upload, err := os.CreateTemp("", "upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(upload.Name())

	_, err = io.Copy(upload, file)
	upload.Close()
	if err != nil {
		return err
	}

	URL, err := processUpload(r.Context(), userID, upload.Name(), filename, folderID)
	if err != nil {
		return err
	}

	respJSON, err := json.Marshal(&imageUploadResponse{URL})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(respJSON)
	return nil
}

func uploadFolder(ctx context.Context, folderID string, userID int) (*string, error) {
	if folderID == "" {
		return nil, nil
	}
	exists, err := utils.FolderExists(ctx, folderID, userID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, utils.NewHTTPError(http.StatusNotFound, "Folder not found.")
	}
	return &folderID, nil
}

func processUpload(ctx context.Context, userID int, uploadPath string, filename, folderID *string) (string, error) {
	id, err := utils.GetID(10, false)
	if err != nil {
		return "", err
	}

	mtype, err := mimetype.DetectFile(uploadPath)
	if err != nil {
		return "", err
	}
	if ext := mtype.Extension(); ext != "" {
		if err := os.Rename(uploadPath, uploadPath+ext); err != nil {
			return "", err
		}
		uploadPath += ext
		defer os.Remove(uploadPath)
	}
	category, _, _ := strings.Cut(mtype.String(), "/")

	var photo utils.PhotoMetadata
	finalPath := uploadPath

	switch category {
	case "image":
		data, err := os.ReadFile(uploadPath)
		if err != nil {
			return "", err
		}
		photo = utils.ExtractPhotoMetadata(data, mtype.String())

		if stripped, err := utils.StripMetadata(data, mtype.String(), mtype.Extension()); err != nil {
			log.Printf("Error stripping metadata from %s: %v\n", id, err)
		} else if !bytes.Equal(stripped, data) {
			finalPath = uploadPath + "-stripped" + mtype.Extension()
			defer os.Remove(finalPath)
			if err := os.WriteFile(finalPath, stripped, 0o600); err != nil {
				return "", err
			}
		}
	case "video":
		outPath := uploadPath + "-stripped" + mtype.Extension()
		defer os.Remove(outPath)
		if err := utils.StripVideoFile(uploadPath, outPath, mtype.Extension()); err != nil {
			log.Printf("Error stripping metadata from %s: %v\n", id, err)
		} else {
			finalPath = outPath
		}
	}

	meta := extractMediaMetadata(finalPath, category)

	size, err := utils.PutObjectFile(ctx, utils.MediaBucket, id, finalPath, mtype.String())
	if err != nil {
		return "", err
	}
	if meta.CoverArt != nil {
		coverType := mimetype.Detect(meta.CoverArt).String()
		if err := utils.PutObject(ctx, utils.CoversBucket, id, meta.CoverArt, coverType); err != nil {
			return "", err
		}
	}

	_, err = utils.DB.Exec(
		ctx,
		`
			INSERT INTO media
				(id, size, mimetype, user_id, filename, width, height, duration_ms, bitrate, codec, framerate, sample_rate, channels, has_cover, folder_id,
				taken_at, camera, lens, focal_length, aperture, exposure_time, iso)
			VALUES
				($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
		`,
		id, size, mtype.String(), userID, filename,
		meta.Width, meta.Height, meta.DurationMs, meta.Bitrate, meta.Codec, meta.Framerate, meta.SampleRate, meta.Channels,
		meta.CoverArt != nil, folderID,
		photo.TakenAt, photo.Camera, photo.Lens, photo.FocalLength, photo.Aperture, photo.ExposureTime, photo.ISO,
	)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s/%s%s", utils.BaseURL, id, mtype.Extension()), nil
}

type renameImageReceive struct {
	Filename string `json:"filename"`
}

type renameImageResp struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
}

func RenameImage(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)
	imageID := r.PathValue("id")

	payload, err := utils.ReadJSONBody[*renameImageReceive](w, r.Body, 1<<10)
	if err != nil {
		return err
	}

	filename := strings.TrimSpace(payload.Filename)
	if filename == "" {
		return utils.NewHTTPError(http.StatusBadRequest, "Filename cannot be empty.")
	}

	var resp renameImageResp
	err = utils.DB.QueryRow(
		r.Context(),
		`
			UPDATE media SET filename = $1
			WHERE id = $2 AND user_id = $3
			RETURNING id, filename
		`,
		filename, imageID, userID,
	).Scan(&resp.ID, &resp.Filename)
	if err != nil {
		return utils.NotFoundIfNoRows(err, "Image not found.")
	}

	utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusOK, Data: resp})
	return nil
}

// /{id} --redirect--> /{user}/{id}

func ImageRedirect(w http.ResponseWriter, r *http.Request) error {
	filename := r.PathValue("id")

	// EeZDFWheuD.png
	imageID, _, _ := strings.Cut(filename, ".")

	var userID int
	err := utils.DB.QueryRow(r.Context(), "SELECT user_id FROM media WHERE id = $1", imageID).Scan(&userID)
	if err != nil {
		utils.WriteCodeError(w, http.StatusNotFound)
		return nil
	}
	user, err := utils.GetUserByID(userID)
	if err != nil {
		return err
	}

	redirectURL := fmt.Sprintf("/%s/%s", user.Name, filename)
	queryParams := r.URL.Query()

	if len(queryParams) > 0 {
		redirectURL += "?" + queryParams.Encode()
	}

	// cross-origin fetch() (eg. the dashboard's text preview) needs this on
	// the redirect response itself, not just the final destination
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
	return nil
}

func ImageGet(w http.ResponseWriter, r *http.Request) error {
	user := r.PathValue("user")
	id := r.PathValue("id")
	mediaID, _, _ := strings.Cut(id, ".")

	// this route is unauthenticated and public,
	// so allowing cross-origin reads (needed for dash text
	// preview, which fetches the body via JS) doesn't expose anything new
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// sandbox to prevent potential malice
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.URL.Query().Get("cover") == "true" {
		return serveCoverArt(w, r, user, mediaID)
	}
	return serveMedia(w, r, user, id, mediaID)
}

func serveCoverArt(w http.ResponseWriter, r *http.Request, user, mediaID string) error {
	var hasCover bool
	err := utils.DB.QueryRow(
		r.Context(),
		`
		SELECT m.has_cover
		FROM media m
		JOIN users ON m.user_id = users.id
			WHERE m.id = $1 AND users.name = $2;
		`,
		mediaID, user,
	).Scan(&hasCover)
	if err != nil || !hasCover {
		utils.WriteCodeError(w, http.StatusNotFound)
		return nil
	}

	width := r.URL.Query().Get("width")
	if width == "" {
		width = "512"
	}

	return serveThumbnail(w, r, utils.CoversBucket, mediaID, width)
}

func serveThumbnail(w http.ResponseWriter, r *http.Request, bucket, mediaID, width string) error {
	thumb, err := utils.GetThumbnail(r.Context(), bucket, mediaID, width)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		if utils.IsNotFound(err) {
			utils.WriteCodeError(w, http.StatusNotFound)
			return nil
		}
		return err
	}

	w.Header().Set("Content-Type", thumb.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(thumb.Data))
	return nil
}

func serveMedia(w http.ResponseWriter, r *http.Request, user, id, mediaID string) error {
	isDashboard := (r.URL.Query().Get("d") == "true")
	wantDownload := (r.URL.Query().Get("download") == "true")

	var mimeType string
	var filename *string
	err := utils.DB.QueryRow(
		r.Context(),
		`
		WITH updated AS (
			UPDATE media
			SET views = views + CASE WHEN $3 = false THEN 1 ELSE 0 END
			WHERE id = $1
			RETURNING mimetype, filename, user_id
		)
		SELECT
			u.mimetype,
			u.filename
		FROM updated u
		JOIN users ON u.user_id = users.id
			WHERE users.name = $2;
		`,
		mediaID, user, isDashboard,
	).Scan(&mimeType, &filename)
	if err != nil {
		return utils.NotFoundIfNoRows(err, http.StatusText(http.StatusNotFound))
	}

	if wantDownload {
		name := id
		if filename != nil && *filename != "" {
			name = *filename
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}

	if width := r.URL.Query().Get("width"); width != "" {
		return serveThumbnail(w, r, utils.MediaBucket, mediaID, width)
	}

	object, err := utils.OpenObject(r.Context(), utils.MediaBucket, mediaID)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		if utils.IsNotFound(err) {
			utils.WriteCodeError(w, http.StatusNotFound)
			return nil
		}
		return err
	}
	defer object.Close()

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, object)
	return nil
}

type GetImagesResp struct {
	ID         string   `json:"id"`
	Date       any      `json:"date"`
	Mimetype   string   `json:"mimetype"`
	Views      int      `json:"views"`
	URL        string   `json:"url"`
	Filename   *string  `json:"filename"`
	Size       int64    `json:"size"`
	Width      *int     `json:"width"`
	Height     *int     `json:"height"`
	DurationMs *int     `json:"duration_ms"`
	Bitrate    *int     `json:"bitrate"`
	Codec      *string  `json:"codec"`
	Framerate  *float64 `json:"framerate"`
	SampleRate *int     `json:"sample_rate"`
	Channels   *int     `json:"channels"`
	HasCover   bool     `json:"has_cover"`

	TakenAt      *string  `json:"taken_at"`
	Camera       *string  `json:"camera"`
	Lens         *string  `json:"lens"`
	FocalLength  *float64 `json:"focal_length"`
	Aperture     *float64 `json:"aperture"`
	ExposureTime *float64 `json:"exposure_time"`
	ISO          *int     `json:"iso"`
}

var imageSortColumns = map[string]string{
	"date_desc":  "date DESC",
	"date_asc":   "date ASC",
	"size_desc":  "size DESC",
	"size_asc":   "size ASC",
	"views_desc": "views DESC",
	"views_asc":  "views ASC",
	"name_asc":   "COALESCE(filename, id) ASC",
	"name_desc":  "COALESCE(filename, id) DESC",
	"taken_desc": "taken_at DESC NULLS LAST, date DESC",
	"taken_asc":  "taken_at ASC NULLS LAST, date ASC",
}

func GetImages(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)

	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 0 {
		page = 0
	}

	orderBy, ok := imageSortColumns[r.URL.Query().Get("sort")]
	if !ok {
		orderBy = imageSortColumns["date_desc"]
	}

	folderID := r.URL.Query().Get("folder_id")
	var folderIDArg *string
	if folderID != "" {
		folderIDArg = &folderID
	}

	const pageSize = 24
	offset := page * pageSize

	rows, err := utils.DB.Query(
		r.Context(),
		fmt.Sprintf(
			`
				SELECT
					id, date, mimetype, views, filename, size,
					width, height, duration_ms, bitrate, codec, framerate, sample_rate, channels,
					has_cover, taken_at, camera, lens, focal_length, aperture, exposure_time, iso
				FROM media
				WHERE user_id = $1 AND folder_id IS NOT DISTINCT FROM $4
				ORDER BY %s, id DESC
				OFFSET ($2)
				LIMIT $3;
			`,
			orderBy,
		),
		userID, offset, pageSize+1, folderIDArg,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	images := make([]GetImagesResp, 0, pageSize+1)
	for rows.Next() {
		var img GetImagesResp
		var date time.Time
		var takenAt *time.Time

		if err := rows.Scan(
			&img.ID, &date, &img.Mimetype, &img.Views, &img.Filename, &img.Size,
			&img.Width, &img.Height, &img.DurationMs, &img.Bitrate, &img.Codec, &img.Framerate, &img.SampleRate, &img.Channels,
			&img.HasCover, &takenAt, &img.Camera, &img.Lens, &img.FocalLength, &img.Aperture, &img.ExposureTime, &img.ISO,
		); err != nil {
			return err
		}

		img.Date = date
		if takenAt != nil {
			s := takenAt.Format("2006-01-02T15:04:05")
			img.TakenAt = &s
		}

		extension := ""
		if m := mimetype.Lookup(img.Mimetype); m != nil {
			extension = m.Extension()
		}
		img.URL = fmt.Sprintf("%s/%s%s", utils.BaseURL, img.ID, extension)
		images = append(images, img)
	}

	if err := rows.Err(); err != nil {
		return err
	}

	hasNext := len(images) > pageSize
	hasPrev := page > 0

	if hasNext {
		images = images[:pageSize]
	}

	utils.WritePaginatedJSONBody(w, utils.PaginatedJSONResponse{
		JSONResponse: utils.JSONResponse{Status: http.StatusOK, Data: images},
		Page:         page,
		PageSize:     pageSize,
		HasNext:      hasNext,
		HasPrev:      hasPrev,
	})
	return nil
}

func DeleteImage(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)
	imageID := r.URL.Query().Get("id")

	var deleted, hasCover bool
	err := utils.DB.QueryRow(
		r.Context(),
		`
			WITH removed AS (
				DELETE FROM media
				WHERE id = $1 AND user_id = $2
				RETURNING COALESCE(size, 0)::bigint * COALESCE(views, 0) AS bandwidth, has_cover
			),
			bumped AS (
				UPDATE users
				SET bandwidth = bandwidth + COALESCE((SELECT SUM(bandwidth) FROM removed), 0)
				WHERE id = $2 AND EXISTS (SELECT 1 FROM removed)
			)
			SELECT EXISTS (SELECT 1 FROM removed), COALESCE((SELECT has_cover FROM removed), false)
		`,
		imageID, userID,
	).Scan(&deleted, &hasCover)
	if err != nil {
		return err
	}

	if deleted {
		go utils.DeleteMediaObjects(r.Context(), imageID, hasCover)

		utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusOK})
		return nil
	}
	utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusNotFound})
	return nil
}

type bulkDeleteReceive struct {
	IDs []string `json:"ids"`
}

func BulkDeleteImages(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)

	payload, err := utils.ReadJSONBody[*bulkDeleteReceive](w, r.Body, 1<<16)
	if err != nil {
		return err
	}

	if len(payload.IDs) == 0 {
		utils.WriteJSONError(w, http.StatusBadRequest, "No ids provided.")
		return nil
	}

	rows, err := utils.DB.Query(
		r.Context(),
		`
			WITH removed AS (
				DELETE FROM media
				WHERE id = ANY($1) AND user_id = $2
				RETURNING id, COALESCE(size, 0)::bigint * COALESCE(views, 0) AS bandwidth, has_cover
			),
			bumped AS (
				UPDATE users
				SET bandwidth = bandwidth + COALESCE((SELECT SUM(bandwidth) FROM removed), 0)
				WHERE id = $2 AND EXISTS (SELECT 1 FROM removed)
			)
			SELECT id, has_cover FROM removed
		`,
		payload.IDs, userID,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	type removedMedia struct {
		id       string
		hasCover bool
	}

	removed := make([]removedMedia, 0, len(payload.IDs))
	for rows.Next() {
		var rm removedMedia
		if err := rows.Scan(&rm.id, &rm.hasCover); err != nil {
			return err
		}
		removed = append(removed, rm)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	deletedIDs := make([]string, 0, len(removed))
	for _, rm := range removed {
		deletedIDs = append(deletedIDs, rm.id)
	}

	ctx := context.WithoutCancel(r.Context())
	go func() {
		for _, rm := range removed {
			utils.DeleteMediaObjects(ctx, rm.id, rm.hasCover)
		}
	}()

	utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusOK, Data: deletedIDs})
	return nil
}

type bulkMoveReceive struct {
	IDs      []string `json:"ids"`
	FolderID *string  `json:"folder_id"`
}

func BulkMoveImages(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)

	payload, err := utils.ReadJSONBody[*bulkMoveReceive](w, r.Body, 1<<16)
	if err != nil {
		return err
	}

	if len(payload.IDs) == 0 {
		utils.WriteJSONError(w, http.StatusBadRequest, "No ids provided.")
		return nil
	}

	if payload.FolderID != nil {
		exists, err := utils.FolderExists(r.Context(), *payload.FolderID, userID)
		if err != nil {
			return err
		}
		if !exists {
			return utils.NewHTTPError(http.StatusNotFound, "Folder not found.")
		}
	}

	rows, err := utils.DB.Query(
		r.Context(),
		`
			UPDATE media
			SET folder_id = $1
			WHERE id = ANY($2) AND user_id = $3
			RETURNING id
		`,
		payload.FolderID, payload.IDs, userID,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	movedIDs := make([]string, 0, len(payload.IDs))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		movedIDs = append(movedIDs, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusOK, Data: movedIDs})
	return nil
}
