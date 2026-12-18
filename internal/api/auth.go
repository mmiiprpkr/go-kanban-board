package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func validPassword(password string) bool { return len(password) >= 8 && len(password) <= 72 }

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if decode(r, &input) != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if !strings.Contains(input.Email, "@") || len(input.Email) > 254 || !validPassword(input.Password) {
		writeError(w, 400, "provide a valid email and a password of 8 to 72 bytes")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, 500, "could not create account")
		return
	}
	var user User
	err = s.db.QueryRow(r.Context(), `INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id,email`, input.Email, string(hash)).Scan(&user.ID, &user.Email)
	if err != nil {
		if strings.Contains(err.Error(), "users_email_key") {
			writeError(w, 409, "email is already registered")
		} else {
			writeError(w, 500, "could not create account")
		}
		return
	}
	if err := s.createDefaultColumns(r.Context(), user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "account created, but default columns could not be created")
		return
	}
	s.issueSession(w, r, user)
}

func (s *Server) createDefaultColumns(ctx context.Context, userID int64) error {
	for _, column := range defaultColumns {
		if _, err := s.db.Exec(ctx, `INSERT INTO board_columns(user_id,id,title,position) VALUES($1,$2,$3,$4) ON CONFLICT(user_id,id) DO NOTHING`, userID, column.ID, column.Title, column.Position); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if decode(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !validPassword(input.NewPassword) {
		writeError(w, http.StatusBadRequest, "new password must be 8 to 72 bytes")
		return
	}

	ctx := r.Context()
	user := currentUser(r)
	var passwordHash string
	if err := s.db.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1`, user.ID).Scan(&passwordHash); err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(input.CurrentPassword)) != nil {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, user.ID, string(newHash)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not change password")
		return
	}
	s.issueSession(w, r, user)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if decode(r, &input) != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	var user User
	var hash string
	err := s.db.QueryRow(r.Context(), `SELECT id,email,password_hash FROM users WHERE email=$1`, strings.ToLower(strings.TrimSpace(input.Email))).Scan(&user.ID, &user.Email, &hash)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil {
		writeError(w, 401, "email or password is incorrect")
		return
	}
	s.issueSession(w, r, user)
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, user User) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		writeError(w, 500, "could not create session")
		return
	}
	token := hex.EncodeToString(bytes)
	digest := sha256.Sum256([]byte(token))
	_, err := s.db.Exec(r.Context(), `INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,$3)`, hex.EncodeToString(digest[:]), user.ID, time.Now().Add(30*24*time.Hour))
	if err != nil {
		writeError(w, 500, "could not create session")
		return
	}
	writeJSON(w, 200, map[string]any{"token": token, "user": user})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, currentUser(r)) }

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "))
	digest := sha256.Sum256([]byte(token))
	_, _ = s.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hex.EncodeToString(digest[:]))
	w.WriteHeader(http.StatusNoContent)
}
