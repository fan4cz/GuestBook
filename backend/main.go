package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/ydb-platform/ydb-go-sdk/v3"
	"github.com/ydb-platform/ydb-go-sdk/v3/query"
	yc "github.com/ydb-platform/ydb-go-yc"
)

type Message struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

type MessagesResponse struct {
	BackendVersion string    `json:"backendVersion"`
	Replica        string    `json:"replica"`
	Messages       []Message `json:"messages"`
}

type CreateMessageRequest struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

type CreateMessageResponse struct {
	BackendVersion string  `json:"backendVersion"`
	Replica        string  `json:"replica"`
	Message        Message `json:"message"`
}

type Server struct {
	db             *ydb.Driver
	backendVersion string
	replica        string
}

func main() {
	initDB := flag.Bool("init-db", false, "create YDB schema and exit")
	flag.Parse()

	ydbDSN := os.Getenv("YDB_DSN")
	if ydbDSN == "" {
		log.Fatal("YDB_DSN environment variable is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	db, err := openYDB(connectCtx, ydbDSN)
	if err != nil {
		log.Fatalf("failed to connect to YDB: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		if err := db.Close(closeCtx); err != nil {
			log.Printf("error closing YDB driver: %v", err)
		}
	}()

	// Особый режим для скрипта инициализации БД
	if *initDB {
		schemaCtx, schemaCancel := context.WithTimeout(ctx, 15*time.Second)
		defer schemaCancel()
		if err := initSchema(schemaCtx, db); err != nil {
			log.Fatalf("failed to initialize YDB schema: %v", err)
		}
		log.Println("YDB schema initialized successfully")
		return
	}

	port := envOrDefault("PORT", "8080")
	srv := &Server{
		db:             db,
		backendVersion: envOrDefault("BACKEND_VERSION", "dev"),
		replica:        envOrDefault("REPLICA_NAME", "local"),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", srv.handleHealth)
	mux.HandleFunc("/api/messages", srv.handleMessages)

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           withCORS(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("starting server on :%s (version=%s, replica=%s)", port, srv.backendVersion, srv.replica)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down server...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("server shutdown error: %v", err)
	}
}

func openYDB(ctx context.Context, dsn string) (*ydb.Driver, error) {
	opts := []ydb.Option{
		yc.WithInternalCA(),
	}

	switch {
	case os.Getenv("YDB_SA_KEY_FILE") != "":
		opts = append(opts, yc.WithServiceAccountKeyFileCredentials(os.Getenv("YDB_SA_KEY_FILE")))
	case os.Getenv("YDB_ACCESS_TOKEN") != "":
		opts = append(opts, ydb.WithAccessTokenCredentials(os.Getenv("YDB_ACCESS_TOKEN")))
	default:
		opts = append(opts, yc.WithMetadataCredentials())
	}

	return ydb.Open(ctx, dsn, opts...)
}

func initSchema(ctx context.Context, db *ydb.Driver) error {
	return db.Query().Exec(ctx, `
		CREATE TABLE IF NOT EXISTS messages (
			id Text NOT NULL,
			author Text NOT NULL,
			text Text NOT NULL,
			created_at Timestamp NOT NULL,
			PRIMARY KEY (id)
		);
	`)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":         "ok",
		"backendVersion": s.backendVersion,
		"replica":        s.replica,
	})
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.getMessages(w, r)
	case http.MethodPost:
		s.postMessage(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rs, err := s.db.Query().QueryResultSet(ctx, `
		SELECT id, author, text, created_at
		FROM messages
		ORDER BY created_at DESC
		LIMIT 50;
	`, query.WithIdempotent())
	if err != nil {
		log.Printf("query messages error: %v", err)
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer func() {
		_ = rs.Close(ctx)
	}()

	messages := make([]Message, 0)
	for {
		row, err := rs.NextRow(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			log.Printf("read row error: %v", err)
			writeError(w, http.StatusInternalServerError, "database read error")
			return
		}

		var m Message
		err = row.ScanNamed(
			query.Named("id", &m.ID),
			query.Named("author", &m.Author),
			query.Named("text", &m.Text),
			query.Named("created_at", &m.CreatedAt),
		)
		if err != nil {
			log.Printf("scan row error: %v", err)
			writeError(w, http.StatusInternalServerError, "database scan error")
			return
		}
		messages = append(messages, m)
	}

	writeJSON(w, http.StatusOK, MessagesResponse{
		BackendVersion: s.backendVersion,
		Replica:        s.replica,
		Messages:       messages,
	})
}

func (s *Server) postMessage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB limit

	var req CreateMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	author := strings.TrimSpace(req.Author)
	text := strings.TrimSpace(req.Text)

	if author == "" || utf8.RuneCountInString(author) > 100 {
		writeError(w, http.StatusBadRequest, "author must be 1..100 characters")
		return
	}
	if text == "" || utf8.RuneCountInString(text) > 1000 {
		writeError(w, http.StatusBadRequest, "text must be 1..1000 characters")
		return
	}

	id, err := newID()
	if err != nil {
		log.Printf("generate id error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	err = s.db.Query().Exec(ctx, `
		UPSERT INTO messages (id, author, text, created_at)
		VALUES ($id, $author, $text, $created_at);
	`,
		query.WithParameters(
			ydb.ParamsBuilder().
				Param("$id").Text(id).
				Param("$author").Text(author).
				Param("$text").Text(text).
				Param("$created_at").Timestamp(now).
				Build(),
		),
		query.WithIdempotent(),
	)
	if err != nil {
		log.Printf("upsert message error: %v", err)
		writeError(w, http.StatusInternalServerError, "database write error")
		return
	}

	writeJSON(w, http.StatusCreated, CreateMessageResponse{
		BackendVersion: s.backendVersion,
		Replica:        s.replica,
		Message: Message{
			ID:        id,
			Author:    author,
			Text:      text,
			CreatedAt: now,
		},
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("write JSON error: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
