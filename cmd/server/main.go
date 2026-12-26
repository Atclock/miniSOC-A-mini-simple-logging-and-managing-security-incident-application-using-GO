package main

import (
	c "context"
	j "encoding/json"
	f "fmt"
	"io"
	l "log"
	"net"
	ht "net/http"
	"strconv"
	s "strings"
	"time"
	t "time"

	g1 "github.com/jackc/pgx/v5/pgxpool"
	g2 "github.com/joho/godotenv"
)

type SeverityReq struct {
	Impact     int `json:"impact"`
	Likelihood int `json:"likelihood"`
}

type SeverityRes struct {
	IncidentID int64  `json:"incident_id"`
	Impact     int    `json:"impact"`
	Likelihood int    `json:"likelihood"`
	RiskScore  int    `json:"risk_score"`
	Severity   string `json:"severity"`
}

type CreateIncReq struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Category    string `json:"category"`
	SourceIP    string `json:"source_ip"`
}

type CreateIncRes struct {
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type AssignReq struct {
	AnalystID int64 `json:"analyst_id"`
}

type AssignRes struct {
	IncidentID int64  `json:"incident_id"`
	AnalystID  int64  `json:"analyst_id"`
	Message    string `json:"message"`
}

type StatusReq struct {
	Status string `json:"status"`
}

type StatusRes struct {
	IncidentID int64  `json:"incident_id"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

type ReportRes struct {
	TotalIncidents int64            `json:"total_incidents"`
	ByStatus       map[string]int64 `json:"by_status"`
	BySeverity     map[string]int64 `json:"by_severity"`
}

func main() {
	if err := g2.Load(); err != nil {
		l.Fatal("Could not load .env: ", err)
	}

	ctx := c.Background()

	db, err := g1.New(ctx, "")
	if err != nil {
		l.Fatal("Database Configuration Failed: ", err)
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		l.Fatal("Database Connection Failed: ", err)
	}

	f.Println("Connected to PostgreSQL!")

	mux := ht.NewServeMux()

	mux.HandleFunc("GET /api/health",
		func(w ht.ResponseWriter, r *ht.Request) {
			w.Header().Set("Content-type", "application/json")
			f.Fprint(w, `{"Status":"Ok", "database":"connected"}`)
		},
	)

	mux.HandleFunc("POST /api/incidents", createInc(db))

	mux.HandleFunc(
		"PATCH /api/incidents/{id}/severity",
		assessSev(db),
	)

	mux.HandleFunc(
		"PATCH /api/incidents/{id}/assign",
		assignAnalyst(db),
	)

	mux.HandleFunc(
		"PATCH /api/incidents/{id}/status",
		changeIncStatus(db),
	)

	mux.HandleFunc(
		"GET /api/reports/summary",
		reportSummary(db),
	)

	mux.Handle("/", ht.FileServer(ht.Dir("web")))

	mux.HandleFunc("GET /api/incidents", listIncidents(db))

	mux.HandleFunc("GET /api/analysts", listAnalysts(db))

	mux.HandleFunc("GET /api/incidents/{id}/events", listIncidentEvents(db))

	l.Println("Minisoc is running at http://127.0.0.1:8080")
	l.Fatal(ht.ListenAndServe("127.0.0.1:8080", mux))
}

func createInc(db *g1.Pool) ht.HandlerFunc {
	return func(w ht.ResponseWriter, r *ht.Request) {
		defer r.Body.Close()

		var input CreateIncReq

		decoder := j.NewDecoder(
			ht.MaxBytesReader(w, r.Body, 1<<20),
		)

		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			ht.Error(w, "Invalid JSON request", ht.StatusBadRequest)
			return
		}

		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			ht.Error(w, "Expected one JSON object", ht.StatusBadRequest)
			return
		}

		input.Title = s.TrimSpace(input.Title)
		input.Description = s.TrimSpace(input.Description)
		input.Category = s.TrimSpace(input.Category)
		input.SourceIP = s.TrimSpace(input.SourceIP)

		if input.Title == "" || len(input.Title) > 120 ||
			input.Description == "" ||
			input.Category == "" || len(input.Category) > 50 {
			ht.Error(w, "Invalid incident fields", ht.StatusBadRequest)
			return
		}

		if input.SourceIP != "" && net.ParseIP(input.SourceIP) == nil {
			ht.Error(w, "Invalid source IP", ht.StatusBadRequest)
			return
		}

		ctx, cancel := c.WithTimeout(r.Context(), 5*t.Second)
		defer cancel()

		tx, err := db.Begin(ctx)
		if err != nil {
			l.Printf("Begin transaction: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		var result CreateIncRes

		err = tx.QueryRow(ctx, `
			INSERT INTO incidents
				(title, description, category, source_ip)
			VALUES
				($1, $2, $3, NULLIF($4::text, '')::inet)
			RETURNING id, status, created_at
			`,
			input.Title,
			input.Description,
			input.Category,
			input.SourceIP,
		).Scan(
			&result.ID,
			&result.Status,
			&result.CreatedAt,
		)

		if err != nil {
			l.Printf("Insert incident: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		_, err = tx.Exec(ctx, `
               INSERT INTO incident_events
                   (incident_id, event_type, notes)
               VALUES ($1, 'created', 'Incident registered')
              `, result.ID)

		if err != nil {
			l.Printf("Insert event: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		// THIS WAS MISSING FFS
		if err := tx.Commit(ctx); err != nil {
			l.Printf("Commit transaction: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", f.Sprintf("/api/incidents/%d", result.ID))
		w.WriteHeader(ht.StatusCreated)
		j.NewEncoder(w).Encode(result)
	}
}

func calculateSev(impact, likelihood int) string {
	score := impact * likelihood

	switch {
	case score <= 4:
		return "Low"
	case score <= 9:
		return "Medium"
	case score <= 16:
		return "High"
	default:
		return "Critical"
	}
}

func assessSev(db *g1.Pool) ht.HandlerFunc {
	return func(w ht.ResponseWriter, r *ht.Request) {
		defer r.Body.Close()

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			ht.Error(w, "Invalid incident ID", ht.StatusBadRequest)
			return
		}

		var input SeverityReq

		decoder := j.NewDecoder(
			ht.MaxBytesReader(w, r.Body, 1<<20),
		)

		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			ht.Error(w, "Invalid JSON request", ht.StatusBadRequest)
			return
		}

		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			ht.Error(w, "Expected one JSON object", ht.StatusBadRequest)
			return
		}

		if input.Impact < 1 || input.Impact > 5 ||
			input.Likelihood < 1 || input.Likelihood > 5 {
			ht.Error(w, "Impact and Likelihood must be 1-5",
				ht.StatusBadRequest)
			return
		}

		score := input.Impact * input.Likelihood
		severity := calculateSev(
			input.Impact,
			input.Likelihood,
		)

		ctx, cancel := c.WithTimeout(r.Context(), 5*t.Second)
		defer cancel()

		tx, err := db.Begin(ctx)
		if err != nil {
			l.Printf("Begin transaction: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		tag, err := tx.Exec(ctx, `
		UPDATE incidents
		SET impact = $1,
			likelihood = $2,
			severity = $3,
			updated_at = NOW()
		WHERE id = $4
		`, input.Impact, input.Likelihood, severity, id)

		if err != nil {
			l.Printf("Update incident: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if tag.RowsAffected() == 0 {
			ht.Error(w, "Incident not Found", ht.StatusNotFound)
			return
		}

		notes := f.Sprintf(
			"Impact: %d, Likelihood: %d, Score: %d, Severity: %s",
			input.Impact, input.Likelihood, score, severity,
		)

		_, err = tx.Exec(ctx, `
			INSERT INTO incident_events
				(incident_id, event_type, notes)
			VALUES ($1, 'Severity_assessed', $2)
			`, id, notes)

		if err != nil {
			l.Printf("Insert severity event: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			l.Printf("Commit severity assessment: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		result := SeverityRes{
			IncidentID: id,
			Impact:     input.Impact,
			Likelihood: input.Likelihood,
			RiskScore:  score,
			Severity:   severity,
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ht.StatusOK)
		if err := j.NewEncoder(w).Encode(result); err != nil {
			l.Printf("Encode severity response: %v", err)
		}
	}
}

func assignAnalyst(db *g1.Pool) ht.HandlerFunc {
	return func(w ht.ResponseWriter, r *ht.Request) {
		defer r.Body.Close()

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			ht.Error(w, "Invalid incident ID", ht.StatusBadRequest)
			return
		}

		var input AssignReq

		decoder := j.NewDecoder(
			ht.MaxBytesReader(w, r.Body, 1<<20),
		)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			ht.Error(w, "Invalid JSON request", ht.StatusBadRequest)
			return
		}

		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			ht.Error(w, "Expected one JSON object", ht.StatusBadRequest)
			return
		}

		if input.AnalystID <= 0 {
			ht.Error(w, "Invalid analyst ID", ht.StatusBadRequest)
			return
		}

		ctx, cancel := c.WithTimeout(r.Context(), 5*t.Second)
		defer cancel()

		tx, err := db.Begin(ctx)
		if err != nil {
			l.Printf("Begin assignment: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		var available bool

		err = tx.QueryRow(ctx, `
            SELECT EXISTS (
                SELECT 1 FROM analysts
                WHERE id = $1 AND active = TRUE
            )
        `, input.AnalystID).Scan(&available)

		if err != nil {
			l.Printf("Check analyst: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if !available {
			ht.Error(w, "Analyst not found or inactive",
				ht.StatusNotFound)
			return
		}

		tag, err := tx.Exec(ctx, `
            UPDATE incidents
            SET analyst_id = $1,
                updated_at = NOW()
            WHERE id = $2
        `, input.AnalystID, id)

		if err != nil {
			l.Printf("Assign analyst: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if tag.RowsAffected() == 0 {
			ht.Error(w, "Incident not found", ht.StatusNotFound)
			return
		}

		_, err = tx.Exec(ctx, `
            INSERT INTO incident_events
                (incident_id, event_type, notes)
            VALUES ($1, 'analyst_assigned', $2)
        `, id, f.Sprintf("Assigned to analyst %d", input.AnalystID))

		if err != nil {
			l.Printf("Record assignment: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			l.Printf("Commit assignment: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		result := AssignRes{
			IncidentID: id,
			AnalystID:  input.AnalystID,
			Message:    "Analyst assigned successfully",
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ht.StatusOK)
		j.NewEncoder(w).Encode(result)
	}
}

func changeIncStatus(db *g1.Pool) ht.HandlerFunc {
	return func(w ht.ResponseWriter, r *ht.Request) {
		defer r.Body.Close()

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			ht.Error(w, "Invalid incident ID", ht.StatusBadRequest)
			return
		}

		var input StatusReq

		decoder := j.NewDecoder(
			ht.MaxBytesReader(w, r.Body, 1<<20),
		)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			ht.Error(w, "Invalid JSON request", ht.StatusBadRequest)
			return
		}

		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			ht.Error(w, "Expected one JSON object", ht.StatusBadRequest)
			return
		}

		input.Status = s.ToLower(s.TrimSpace(input.Status))

		switch input.Status {
		case "open", "investigating", "resolved":
			// Valid status.
		default:
			ht.Error(w, "Invalid incident status", ht.StatusBadRequest)
			return
		}

		ctx, cancel := c.WithTimeout(r.Context(), 5*t.Second)
		defer cancel()

		tx, err := db.Begin(ctx)
		if err != nil {
			l.Printf("Begin status transaction: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		tag, err := tx.Exec(ctx, `
            UPDATE incidents
			SET status = $1::text,
                updated_at = NOW(),
                resolved_at = CASE
					WHEN $1::text = 'resolved' THEN NOW()
                    ELSE NULL
                END
            WHERE id = $2
        `, input.Status, id)

		if err != nil {
			l.Printf("Update incident status: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if tag.RowsAffected() == 0 {
			ht.Error(w, "Incident not found", ht.StatusNotFound)
			return
		}

		_, err = tx.Exec(ctx, `
            INSERT INTO incident_events
                (incident_id, event_type, notes)
            VALUES ($1, 'status_changed', $2)
        `, id, "Status changed to "+input.Status)

		if err != nil {
			l.Printf("Insert status event: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			l.Printf("Commit status transaction: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		result := StatusRes{
			IncidentID: id,
			Status:     input.Status,
			Message:    "Incident status updated",
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ht.StatusOK)
		j.NewEncoder(w).Encode(result)
	}
}

func readCounts(
	ctx c.Context,
	db *g1.Pool,
	query string,
	counts map[string]int64,
) error {
	rows, err := db.Query(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var category string
		var count int64

		if err := rows.Scan(&category, &count); err != nil {
			return err
		}

		counts[category] = count
	}

	return rows.Err()
}

func reportSummary(db *g1.Pool) ht.HandlerFunc {
	return func(w ht.ResponseWriter, r *ht.Request) {
		ctx, cancel := c.WithTimeout(r.Context(), 5*t.Second)
		defer cancel()

		report := ReportRes{
			ByStatus: map[string]int64{
				"open":          0,
				"investigating": 0,
				"resolved":      0,
			},
			BySeverity: map[string]int64{
				"Low":        0,
				"Medium":     0,
				"High":       0,
				"Critical":   0,
				"Unassessed": 0,
			},
		}

		// 1. Count all incidents.
		err := db.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM incidents
        `).Scan(&report.TotalIncidents)

		if err != nil {
			l.Printf("Count incidents: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		// 2. Count incidents by status.
		err = readCounts(ctx, db, `
            SELECT status, COUNT(*)
            FROM incidents
            GROUP BY status
        `, report.ByStatus)

		if err != nil {
			l.Printf("Count by status: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		// 3. Count incidents by severity.
		err = readCounts(ctx, db, `
            SELECT COALESCE(severity, 'Unassessed'), COUNT(*)
            FROM incidents
            GROUP BY COALESCE(severity, 'Unassessed')
        `, report.BySeverity)

		if err != nil {
			l.Printf("Count by severity: %v", err)
			ht.Error(w, "Database error", ht.StatusInternalServerError)
			return
		}

		// 4. Return the report.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ht.StatusOK)

		if err := j.NewEncoder(w).Encode(report); err != nil {
			l.Printf("Encode report: %v", err)
		}
	}
}
