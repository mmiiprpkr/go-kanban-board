package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct{ db *pgxpool.Pool }

func NewServer(db *pgxpool.Pool) *Server { return &Server{db: db} }

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("POST /auth/register", s.register)
	mux.HandleFunc("POST /auth/login", s.login)
	mux.Handle("POST /auth/change-password", s.requireAuth(http.HandlerFunc(s.changePassword)))
	mux.Handle("POST /auth/logout", s.requireAuth(http.HandlerFunc(s.logout)))
	mux.Handle("GET /auth/me", s.requireAuth(http.HandlerFunc(s.me)))
	mux.Handle("GET /columns", s.requireAuth(http.HandlerFunc(s.listColumns)))
	mux.Handle("POST /columns", s.requireAuth(http.HandlerFunc(s.createColumn)))
	mux.Handle("GET /board", s.requireAuth(http.HandlerFunc(s.board)))
	mux.Handle("GET /todos", s.requireAuth(http.HandlerFunc(s.listTodos)))
	mux.Handle("POST /todos", s.requireAuth(http.HandlerFunc(s.createTodo)))
	mux.Handle("PATCH /todos/{id}/move", s.requireAuth(http.HandlerFunc(s.moveTodo)))
	mux.Handle("PATCH /todos/{id}", s.requireAuth(http.HandlerFunc(s.updateTodo)))
	mux.Handle("DELETE /todos/{id}", s.requireAuth(http.HandlerFunc(s.deleteTodo)))
	return mux
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(auth, "Bearer ") {
			writeError(w, 401, "authentication required")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		digest := sha256.Sum256([]byte(token))
		var user User
		err := s.db.QueryRow(r.Context(), `SELECT u.id,u.email FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now()`, hex.EncodeToString(digest[:])).Scan(&user.ID, &user.Email)
		if err != nil {
			writeError(w, 401, "invalid or expired session")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey{}, user)))
	})
}

type userContextKey struct{}

func currentUser(r *http.Request) User {
	user, _ := r.Context().Value(userContextKey{}).(User)
	return user
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil && id < 1 {
		err = fmt.Errorf("invalid id")
	}
	return id, err
}
func decode(r *http.Request, dst any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(dst)
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func OpenDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

var schema = `CREATE TABLE IF NOT EXISTS users (
 id BIGSERIAL PRIMARY KEY,
 email TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
 token_hash TEXT PRIMARY KEY,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 expires_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions(user_id);
CREATE TABLE IF NOT EXISTS board_columns (
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 id TEXT NOT NULL,
 title TEXT NOT NULL,
 position INTEGER NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,id)
);
CREATE TABLE IF NOT EXISTS todos (
 id BIGSERIAL PRIMARY KEY,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 title TEXT NOT NULL,
 description TEXT NOT NULL DEFAULT '',
 column_name TEXT NOT NULL,
 position INTEGER NOT NULL DEFAULT 0,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE todos DROP CONSTRAINT IF EXISTS todos_column_name_check;
ALTER TABLE todos ALTER COLUMN column_name DROP DEFAULT;
INSERT INTO board_columns(user_id,id,title,position)
 SELECT users.id, defaults.id, defaults.title, defaults.position
 FROM users CROSS JOIN (VALUES ('todo','To do',0),('in_progress','In progress',1),('done','Done',2)) AS defaults(id,title,position)
 ON CONFLICT(user_id,id) DO NOTHING;
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='todos_user_column_fkey') THEN
  ALTER TABLE todos ADD CONSTRAINT todos_user_column_fkey FOREIGN KEY(user_id,column_name) REFERENCES board_columns(user_id,id);
 END IF;
END $$;
CREATE INDEX IF NOT EXISTS todos_board_idx ON todos(user_id,column_name,position);
CREATE INDEX IF NOT EXISTS board_columns_order_idx ON board_columns(user_id,position);`

func Migrate(ctx context.Context, db *pgxpool.Pool) error { _, err := db.Exec(ctx, schema); return err }
