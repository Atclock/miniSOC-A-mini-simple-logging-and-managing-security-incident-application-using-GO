package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type IncidentListRow struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	SourceIP    string    `json:"source_ip"`
	Status      string    `json:"status"`
	Impact      int       `json:"impact"`
	Likelihood  int       `json:"likelihood"`
	Severity    string    `json:"severity"`
	AnalystID   int64     `json:"analyst_id"`
	AnalystName string    `json:"analyst_name"`
	CreatedAt   time.Time `json:"created_at"`
}

type AnalystListRow struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Active   bool   `json:"active"`
}

type IncidentEventRow struct {
	ID        int64     `json:"id"`
	EventType string    `json:"event_type"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
}

func listIncidents(db *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		rows, err := db.Query(ctx, `
            SELECT i.id, i.title, i.description, i.category,
                   COALESCE(i.source_ip::text, ''), i.status,
                   COALESCE(i.impact, 0), COALESCE(i.likelihood, 0),
                   COALESCE(i.severity, 'Unassessed'),
                   COALESCE(i.analyst_id, 0), COALESCE(a.full_name, ''),
                   i.created_at
            FROM incidents i
            LEFT JOIN analysts a ON i.analyst_id = a.id
            ORDER BY i.created_at DESC, i.id DESC
            LIMIT 200
        `)
		if err != nil {
			log.Printf("List incidents: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		incidents := make([]IncidentListRow, 0)
		for rows.Next() {
			var item IncidentListRow
			if err := rows.Scan(
				&item.ID, &item.Title, &item.Description, &item.Category,
				&item.SourceIP, &item.Status, &item.Impact, &item.Likelihood,
				&item.Severity, &item.AnalystID, &item.AnalystName, &item.CreatedAt,
			); err != nil {
				log.Printf("Scan incident: %v", err)
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}
			incidents = append(incidents, item)
		}
		if err := rows.Err(); err != nil {
			log.Printf("Incident rows: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, incidents)
	}
}

func listAnalysts(db *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		rows, err := db.Query(ctx, `
            SELECT id, full_name, email, active
            FROM analysts
            ORDER BY full_name, id
        `)
		if err != nil {
			log.Printf("List analysts: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		analysts := make([]AnalystListRow, 0)
		for rows.Next() {
			var item AnalystListRow
			if err := rows.Scan(&item.ID, &item.FullName, &item.Email, &item.Active); err != nil {
				log.Printf("Scan analyst: %v", err)
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}
			analysts = append(analysts, item)
		}
		if err := rows.Err(); err != nil {
			log.Printf("Analyst rows: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, analysts)
	}
}

func listIncidentEvents(db *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		incidentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || incidentID <= 0 {
			http.Error(w, "Invalid incident ID", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		rows, err := db.Query(ctx, `
            SELECT id, event_type, COALESCE(notes, ''), created_at
            FROM incident_events
            WHERE incident_id = $1
            ORDER BY id DESC
        `, incidentID)
		if err != nil {
			log.Printf("List incident events: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		events := make([]IncidentEventRow, 0)
		for rows.Next() {
			var item IncidentEventRow
			if err := rows.Scan(&item.ID, &item.EventType, &item.Notes, &item.CreatedAt); err != nil {
				log.Printf("Scan incident event: %v", err)
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}
			events = append(events, item)
		}
		if err := rows.Err(); err != nil {
			log.Printf("Incident event rows: %v", err)
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, events)
	}
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("Encode JSON: %v", err)
	}
}
