package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

func (s *Server) listColumns(w http.ResponseWriter, r *http.Request) {
	columns, err := s.columns(r.Context(), currentUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load columns")
		return
	}
	writeJSON(w, http.StatusOK, columns)
}

func (s *Server) columns(ctx context.Context, userID int64) ([]BoardColumn, error) {
	rows, err := s.db.Query(ctx, `SELECT id,title,position FROM board_columns WHERE user_id=$1 ORDER BY position,id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := []BoardColumn{}
	for rows.Next() {
		var column BoardColumn
		if err := rows.Scan(&column.ID, &column.Title, &column.Position); err != nil {
			return nil, err
		}
		columns = append(columns, column)
	}
	return columns, rows.Err()
}

func (s *Server) createColumn(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title string `json:"title"`
	}
	if decode(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || len(input.Title) > 60 {
		writeError(w, http.StatusBadRequest, "title is required and must be at most 60 characters")
		return
	}
	userID := currentUser(r).ID
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	var position int
	if err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(position)+1,0) FROM board_columns WHERE user_id=$1`, userID).Scan(&position); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	columnID, err := newColumnID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	var column BoardColumn
	err = tx.QueryRow(ctx, `INSERT INTO board_columns(user_id,id,title,position) VALUES($1,$2,$3,$4) RETURNING id,title,position`, userID, columnID, input.Title, position).Scan(&column.ID, &column.Title, &column.Position)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create column")
		return
	}
	writeJSON(w, http.StatusCreated, column)
}

func newColumnID() (string, error) {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return "col_" + hex.EncodeToString(bytes), nil
}

func (s *Server) board(w http.ResponseWriter, r *http.Request) {
	columns, err := s.columns(r.Context(), currentUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load board")
		return
	}
	todos, err := s.todos(r.Context(), currentUser(r).ID)
	if err != nil {
		writeError(w, 500, "could not load board")
		return
	}
	for i := range columns {
		columns[i].Todos = []Todo{}
	}
	byID := make(map[string]int, len(columns))
	for i, col := range columns {
		byID[col.ID] = i
	}
	for _, item := range todos {
		if i, ok := byID[item.Column]; ok {
			columns[i].Todos = append(columns[i].Todos, item)
		}
	}
	writeJSON(w, 200, Board{Columns: columns})
}
