package routes

import (
	"errors"
	"img/utils"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type userReceive struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type changePasswordReceive struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func RegisterUser(w http.ResponseWriter, r *http.Request) error {
	payload, err := utils.ReadJSONBody[*userReceive](w, r.Body, 1<<20)
	if err != nil {
		return err
	}

	user, err := utils.CreateUser(payload.Username, payload.Password)
	if err != nil {
		return err
	}

	resp := utils.JSONResponse{Status: 200, Data: user}
	utils.WriteJSONBody(w, resp)
	return nil
}

func ChangePassword(w http.ResponseWriter, r *http.Request) error {
	payload, err := utils.ReadJSONBody[*changePasswordReceive](w, r.Body, 1<<20)
	if err != nil {
		return err
	}

	userID := utils.GetUserID(r)
	user, err := utils.GetUserByID(userID)
	if err != nil {
		return err
	}

	var oldHash []byte
	err = utils.DB.QueryRow(r.Context(), "SELECT password FROM users WHERE id = $1", userID).Scan(&oldHash)
	if err != nil {
		return err
	}

	err = bcrypt.CompareHashAndPassword(oldHash, []byte(payload.OldPassword))
	if err != nil {
		utils.WriteJSONError(w, http.StatusForbidden, "Old password does not match.")
		return nil
	}
	if err := user.SetPassword(payload.NewPassword); err != nil {
		return err
	}

	if err := user.BumpSessionVersion(); err != nil {
		return err
	}

	if _, err := utils.DB.Exec(r.Context(), "DELETE FROM tokens WHERE user_id = $1", userID); err != nil {
		return err
	}

	cookie := utils.CreateDashSessionCookie(user)
	http.SetCookie(w, &cookie)

	resp := utils.JSONResponse{Status: 200, Data: "ok"}
	utils.WriteJSONBody(w, resp)
	return nil
}

func LoginUser(w http.ResponseWriter, r *http.Request) error {
	payload, err := utils.ReadJSONBody[*userReceive](w, r.Body, 1<<20)
	if err != nil {
		return err
	}

	user, err := utils.LoginUser(payload.Username, payload.Password)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			utils.WriteCodeError(w, http.StatusUnauthorized)
			return nil
		}

		return err
	}

	cookie := utils.CreateDashSessionCookie(user)
	http.SetCookie(w, &cookie)

	resp := utils.JSONResponse{Status: 200, Data: user}
	utils.WriteJSONBody(w, resp)
	return nil
}

type dashboardStatistics struct {
	TotalImages    int   `json:"total_images"`
	StorageUsage   int64 `json:"storage_usage"`
	MonthlyUploads int   `json:"monthly_uploads"`
	UserBandwidth  int64 `json:"user_bandwidth"`
}

func DashboardStatistics(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)
	query := `
		SELECT
			COUNT(*),
			COALESCE(SUM(COALESCE(size, 0)), 0),
			(
				SELECT COUNT(*) FROM media_events
				WHERE user_id = $1 AND kind = 'upload' AND created_at >= date_trunc('month', CURRENT_DATE)
			),
			COALESCE(SUM(COALESCE(size, 0)::bigint * COALESCE(views, 0)), 0)
				+ COALESCE((SELECT bandwidth FROM users WHERE id = $1), 0)
		FROM media
		WHERE user_id = $1
	`

	var stats dashboardStatistics
	err := utils.DB.QueryRow(r.Context(), query, userID).Scan(&stats.TotalImages, &stats.StorageUsage, &stats.MonthlyUploads, &stats.UserBandwidth)
	if err != nil {
		return err
	}

	p := utils.JSONResponse{Status: http.StatusOK, Data: stats}
	utils.WriteJSONBody(w, p)
	return nil
}

type dailyStat struct {
	Date    string `json:"date"`
	Uploads int    `json:"uploads"`
	Deletes int    `json:"deletes"`
	Bytes   int64  `json:"bytes"`
}

type timeseriesResponse struct {
	Days          []dailyStat `json:"days"`
	BaselineBytes int64       `json:"baseline_bytes"`
}

func DashboardTimeseries(w http.ResponseWriter, r *http.Request) error {
	userID := utils.GetUserID(r)

	const windowDays = 29

	rows, err := utils.DB.Query(
		r.Context(),
		`
			WITH days AS (
				SELECT generate_series(
					CURRENT_DATE - $2::int,
					CURRENT_DATE,
					'1 day'
				)::date AS day
			),
			daily AS (
				SELECT
					date_trunc('day', created_at)::date AS day,
					COUNT(*) FILTER (WHERE kind = 'upload') AS uploads,
					COUNT(*) FILTER (WHERE kind = 'delete') AS deletes,
					COALESCE(SUM(CASE WHEN kind = 'upload' THEN size ELSE -size END), 0) AS bytes
				FROM media_events
				WHERE user_id = $1 AND created_at >= CURRENT_DATE - $2::int
				GROUP BY 1
			)
			SELECT
				d.day,
				COALESCE(daily.uploads, 0),
				COALESCE(daily.deletes, 0),
				COALESCE(daily.bytes, 0),
				(SELECT COALESCE(SUM(COALESCE(size, 0)), 0) FROM media WHERE user_id = $1)
			FROM days d
			LEFT JOIN daily ON daily.day = d.day
			ORDER BY d.day;
		`,
		userID, windowDays,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	days := make([]dailyStat, 0, windowDays+1)
	var windowBytes, totalBytes int64
	for rows.Next() {
		var day time.Time
		var stat dailyStat
		if err := rows.Scan(&day, &stat.Uploads, &stat.Deletes, &stat.Bytes, &totalBytes); err != nil {
			return err
		}
		stat.Date = day.Format("2006-01-02")
		windowBytes += stat.Bytes
		days = append(days, stat)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	resp := timeseriesResponse{Days: days, BaselineBytes: totalBytes - windowBytes}
	utils.WriteJSONBody(w, utils.JSONResponse{Status: http.StatusOK, Data: resp})
	return nil
}

func DashboardPing(w http.ResponseWriter, r *http.Request) error {
	p := utils.JSONResponse{Status: http.StatusOK, Data: "pong"}
	utils.WriteJSONBody(w, p)
	return nil
}

func ResetToken(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	userID := utils.GetUserID(r)

	token, err := utils.CreateToken(userID)
	if err != nil {
		return err
	}

	_, err = utils.DB.Exec(ctx, `
		INSERT INTO tokens (user_id, token)
			VALUES ($1, $2)
		ON CONFLICT (user_id)
			DO UPDATE SET token = $2
	`, userID, token)
	if err != nil {
		return err
	}

	p := utils.JSONResponse{Status: http.StatusOK, Data: token}
	utils.WriteJSONBody(w, p)
	return nil
}

func LogoutUser(w http.ResponseWriter, r *http.Request) error {
	cookie := utils.CreateInvalidDashSessionCookie()
	http.SetCookie(w, &cookie)

	// TODO: perhaps logging?

	resp := utils.JSONResponse{Status: 200, Data: "ok"}
	utils.WriteJSONBody(w, resp)
	return nil
}
