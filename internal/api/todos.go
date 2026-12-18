package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Server) listTodos(w http.ResponseWriter, r *http.Request) {
	todos, err := s.todos(r.Context(), currentUser(r).ID)
	if err != nil {
		writeError(w, 500, "could not load todos")
		return
	}
	writeJSON(w, 200, todos)
}

func (s *Server) todos(ctx context.Context, userID int64) ([]Todo, error) {
	rows, err := s.db.Query(ctx, `SELECT id,title,description,column_name,position,created_at,updated_at FROM todos WHERE user_id=$1 ORDER BY column_name,position,id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Todo{}
	for rows.Next() {
		var t Todo
		if err := rows.Scan(&t.ID, &t.Title, &t.Description, &t.Column, &t.Position, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

func (s *Server) createTodo(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Column      string `json:"column"`
	}
	if decode(r, &input) != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || len(input.Title) > 200 {
		writeError(w, 400, "title is required and must be at most 200 characters")
		return
	}
	if input.Column == "" {
		if err := s.db.QueryRow(r.Context(), `SELECT id FROM board_columns WHERE user_id=$1 ORDER BY position,id LIMIT 1`, currentUser(r).ID).Scan(&input.Column); err != nil {
			writeError(w, http.StatusBadRequest, "create a board column before adding a todo")
			return
		}
	}
	var columnExists bool
	if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM board_columns WHERE user_id=$1 AND id=$2)`, currentUser(r).ID, input.Column).Scan(&columnExists); err != nil {
		writeError(w, http.StatusInternalServerError, "could not validate column")
		return
	}
	if !columnExists {
		writeError(w, http.StatusBadRequest, "column does not exist on this board")
		return
	}
	var item Todo
	err := s.db.QueryRow(r.Context(), `INSERT INTO todos(user_id,title,description,column_name,position) VALUES($1,$2,$3,$4,COALESCE((SELECT MAX(position)+1 FROM todos WHERE user_id=$1 AND column_name=$4),0)) RETURNING id,title,description,column_name,position,created_at,updated_at`, currentUser(r).ID, input.Title, input.Description, input.Column).Scan(&item.ID, &item.Title, &item.Description, &item.Column, &item.Position, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, 500, "could not create todo")
		return
	}
	writeJSON(w, 201, item)
}

func (s *Server) updateTodo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, 400, "invalid todo id")
		return
	}
	var input struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Column      *string `json:"column"`
		Position    *int    `json:"position"`
	}
	if decode(r, &input) != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	if input.Title != nil {
		v := strings.TrimSpace(*input.Title)
		if v == "" || len(v) > 200 {
			writeError(w, 400, "title must be 1 to 200 characters")
			return
		}
		input.Title = &v
	}
	if input.Column != nil {
		var columnExists bool
		if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM board_columns WHERE user_id=$1 AND id=$2)`, currentUser(r).ID, *input.Column).Scan(&columnExists); err != nil {
			writeError(w, http.StatusInternalServerError, "could not validate column")
			return
		}
		if !columnExists {
			writeError(w, http.StatusBadRequest, "column does not exist on this board")
			return
		}
	}
	var item Todo
	err = s.db.QueryRow(r.Context(), `UPDATE todos SET title=COALESCE($3,title),description=COALESCE($4,description),column_name=COALESCE($5,column_name),position=COALESCE($6,position),updated_at=now() WHERE id=$1 AND user_id=$2 RETURNING id,title,description,column_name,position,created_at,updated_at`, id, currentUser(r).ID, input.Title, input.Description, input.Column, input.Position).Scan(&item.ID, &item.Title, &item.Description, &item.Column, &item.Position, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "todo not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not update todo")
		return
	}
	writeJSON(w, 200, item)
}

func (s *Server) moveTodo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid todo id")
		return
	}
	var input struct {
		Column   string `json:"column"`
		Position *int   `json:"position"`
	}
	if decode(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if input.Position != nil && *input.Position < 0 {
		writeError(w, http.StatusBadRequest, "position must be zero or greater")
		return
	}

	ctx := r.Context()
	userID := currentUser(r).ID
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	defer tx.Rollback(ctx)
	// Serialize board moves for this user so concurrent drag operations do not
	// assign the same card positions.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	var destinationExists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM board_columns WHERE user_id=$1 AND id=$2)`, userID, input.Column).Scan(&destinationExists); err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	if !destinationExists {
		writeError(w, http.StatusBadRequest, "column does not exist on this board")
		return
	}
	var source string
	err = tx.QueryRow(ctx, `SELECT column_name FROM todos WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, userID).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "todo not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}

	destinationIDs, err := todoIDsInColumn(ctx, tx, userID, input.Column)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	var sourceIDs []int64
	if source != input.Column {
		sourceIDs, err = todoIDsInColumn(ctx, tx, userID, source)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not move todo")
			return
		}
	}
	sourceIDs, destinationIDs, _ = moveOrder(sourceIDs, destinationIDs, id, source == input.Column, input.Position)

	if source != input.Column {
		if _, err = tx.Exec(ctx, `UPDATE todos SET column_name=$3,updated_at=now() WHERE id=$1 AND user_id=$2`, id, userID, input.Column); err != nil {
			writeError(w, http.StatusInternalServerError, "could not move todo")
			return
		}
		if err = setPositions(ctx, tx, userID, source, sourceIDs); err != nil {
			writeError(w, http.StatusInternalServerError, "could not move todo")
			return
		}
	} else if _, err = tx.Exec(ctx, `UPDATE todos SET updated_at=now() WHERE id=$1 AND user_id=$2`, id, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	if err = setPositions(ctx, tx, userID, input.Column, destinationIDs); err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	var item Todo
	err = tx.QueryRow(ctx, `SELECT id,title,description,column_name,position,created_at,updated_at FROM todos WHERE id=$1 AND user_id=$2`, id, userID).Scan(&item.ID, &item.Title, &item.Description, &item.Column, &item.Position, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not move todo")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func todoIDsInColumn(ctx context.Context, tx pgx.Tx, userID int64, column string) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM todos WHERE user_id=$1 AND column_name=$2 ORDER BY position,id`, userID, column)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func removeID(ids []int64, target int64) []int64 {
	for i, id := range ids {
		if id == target {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}

func insertID(ids []int64, position int, id int64) []int64 {
	ids = append(ids, 0)
	copy(ids[position+1:], ids[position:])
	ids[position] = id
	return ids
}

func moveOrder(sourceIDs, destinationIDs []int64, id int64, sameColumn bool, requestedPosition *int) ([]int64, []int64, int) {
	if sameColumn {
		destinationIDs = removeID(destinationIDs, id)
	} else {
		sourceIDs = removeID(sourceIDs, id)
	}
	position := len(destinationIDs)
	if requestedPosition != nil {
		position = *requestedPosition
		if position > len(destinationIDs) {
			position = len(destinationIDs)
		}
	}
	destinationIDs = insertID(destinationIDs, position, id)
	return sourceIDs, destinationIDs, position
}

func setPositions(ctx context.Context, tx pgx.Tx, userID int64, column string, ids []int64) error {
	for position, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE todos SET column_name=$3,position=$4 WHERE id=$1 AND user_id=$2`, id, userID, column, position); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) deleteTodo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, 400, "invalid todo id")
		return
	}
	result, err := s.db.Exec(r.Context(), `DELETE FROM todos WHERE id=$1 AND user_id=$2`, id, currentUser(r).ID)
	if err != nil {
		writeError(w, 500, "could not delete todo")
		return
	}
	if result.RowsAffected() == 0 {
		writeError(w, 404, "todo not found")
		return
	}
	w.WriteHeader(204)
}
