package main

import (
	c "context"
	j "encoding/json"
	f "fmt"
	"io"
	l "log"
	"net"
	ht "net/http"
	s "strings"
	"time"
	t "time"

	g1 "github.com/jackc/pgx/v5/pgxpool"
	g2 "github.com/joho/godotenv"
)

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

	mux.Handle("/", ht.FileServer(ht.Dir("Web")))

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
