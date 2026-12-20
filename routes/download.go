package routes

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"img/utils"
	"io"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
)

const maxBulkDownloadFiles = 2000

type downloadEntry struct {
	id       string
	name     string
	dir      string
	size     int64
	modified time.Time
}

type downloadPlan struct {
	dirs    []string
	entries []downloadEntry
	size    int64
	zipName string
}

type bulkDownloadReceive struct {
	IDs []string `json:"ids"`
}

type bulkDownloadCheckResp struct {
	Files int   `json:"files"`
	Size  int64 `json:"size"`
}

func BulkDownloadCheck(w http.ResponseWriter, r *http.Request) error {
	payload, err := utils.ReadJSONBody[*bulkDownloadReceive](w, r.Body, 1<<16)
	if err != nil {
		return err
	}

	plan, err := planDownload(r.Context(), utils.GetUserID(r), payload.IDs)
	if err != nil {
		return err
	}

	resp := utils.JSONResponse{Status: 200, Data: bulkDownloadCheckResp{len(plan.entries), plan.size}}
	respJSON, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(respJSON)
	return nil
}

func BulkDownload(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		return utils.NewHTTPError(http.StatusBadRequest, "Invalid form.")
	}

	plan, err := planDownload(r.Context(), utils.GetUserID(r), strings.Split(r.PostFormValue("ids"), ","))
	if err != nil {
		return err
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", plan.zipName))
	w.Header().Set("Cache-Control", "no-store")

	zw := zip.NewWriter(w)

	for _, dir := range plan.dirs {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: dir + "/", Method: zip.Store, Modified: time.Now()}); err != nil {
			abortDownload(err)
		}
	}

	for _, e := range plan.entries {
		if err := writeZipEntry(r.Context(), zw, e); err != nil {
			if r.Context().Err() != nil {
				abortDownload(nil)
			}
			abortDownload(fmt.Errorf("%s: %w", e.id, err))
		}
	}

	if err := zw.Close(); err != nil {
		abortDownload(err)
	}
	return nil
}

func abortDownload(err error) {
	if err != nil {
		log.Printf("Bulk download aborted: %v\n", err)
	}
	panic(http.ErrAbortHandler)
}

func writeZipEntry(ctx context.Context, zw *zip.Writer, e downloadEntry) error {
	body, err := utils.GetObjectStream(ctx, utils.MediaBucket, e.id)
	if err != nil {
		if utils.IsNotFound(err) {
			log.Printf("Bulk download: skipping %s, object not found\n", e.id)
			return nil
		}
		return err
	}
	defer body.Close()

	f, err := zw.CreateHeader(&zip.FileHeader{
		Name:     path.Join(e.dir, e.name),
		Method:   zip.Store,
		Modified: e.modified,
	})
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	return err
}

func planDownload(ctx context.Context, userID int, ids []string) (*downloadPlan, error) {
	ids = cleanIDs(ids)
	if len(ids) == 0 {
		return nil, utils.NewHTTPError(http.StatusBadRequest, "No ids provided.")
	}

	plan := &downloadPlan{}

	dirRows, err := utils.DB.Query(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id, NULL::text AS parent_id, name, 0 AS depth FROM folders WHERE id = ANY($2) AND user_id = $1
			UNION ALL
			SELECT f.id, f.parent_id, f.name, t.depth + 1
			FROM folders f JOIN tree t ON f.parent_id = t.id
			WHERE f.user_id = $1
		)
		SELECT id, parent_id, name FROM tree ORDER BY depth, name, id
	`, userID, ids)
	if err != nil {
		return nil, err
	}

	folderDirs := map[string]string{}
	usedNames := map[string]map[string]bool{}
	var topDirs []string
	for dirRows.Next() {
		var id, name string
		var parentID *string
		if err := dirRows.Scan(&id, &parentID, &name); err != nil {
			dirRows.Close()
			return nil, err
		}

		parent := ""
		if parentID != nil {
			parent = folderDirs[*parentID]
		}
		dir := path.Join(parent, uniqueName(usedNames, parent, sanitizeName(name, "folder")))

		folderDirs[id] = dir
		plan.dirs = append(plan.dirs, dir)
		if parentID == nil {
			topDirs = append(topDirs, dir)
		}
	}
	dirRows.Close()
	if err := dirRows.Err(); err != nil {
		return nil, err
	}

	folderIDs := make([]string, 0, len(folderDirs))
	for id := range folderDirs {
		folderIDs = append(folderIDs, id)
	}

	rows, err := utils.DB.Query(ctx, `
		SELECT id, filename, mimetype, COALESCE(size, 0)::bigint, COALESCE(date, current_timestamp), folder_id
		FROM media
		WHERE user_id = $1 AND (id = ANY($2) OR folder_id = ANY($3))
		ORDER BY date, id
	`, userID, ids, folderIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	looseFiles := 0
	for rows.Next() {
		var e downloadEntry
		var filename, folderID *string
		var mimeType string
		if err := rows.Scan(&e.id, &filename, &mimeType, &e.size, &e.modified, &folderID); err != nil {
			return nil, err
		}

		if dir, ok := folderDirs[deref(folderID)]; ok && folderID != nil {
			e.dir = dir
		} else {
			looseFiles++
		}

		fallback := e.id
		if m := mimetype.Lookup(mimeType); m != nil {
			fallback += m.Extension()
		}
		e.name = uniqueName(usedNames, e.dir, sanitizeName(deref(filename), fallback))

		plan.entries = append(plan.entries, e)
		plan.size += e.size
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(plan.entries) == 0 {
		return nil, utils.NewHTTPError(http.StatusBadRequest, "Nothing to download.")
	}
	if len(plan.entries) > maxBulkDownloadFiles {
		return nil, utils.NewHTTPError(http.StatusBadRequest,
			fmt.Sprintf("Too many files (%d), the limit is %d per download.", len(plan.entries), maxBulkDownloadFiles))
	}

	plan.zipName = fmt.Sprintf("meteorite-%s.zip", time.Now().Format("2006-01-02"))
	if len(topDirs) == 1 && looseFiles == 0 {
		plan.zipName = topDirs[0] + ".zip"
	}

	return plan, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func cleanIDs(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func sanitizeName(name, fallback string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." {
		return fallback
	}
	return name
}

func uniqueName(used map[string]map[string]bool, dir, name string) string {
	if used[dir] == nil {
		used[dir] = map[string]bool{}
	}

	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	candidate := name
	for n := 1; used[dir][strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	used[dir][strings.ToLower(candidate)] = true
	return candidate
}
