package api

import "time"

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

type Todo struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Column      string    `json:"column"`
	Position    int       `json:"position"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Board struct {
	Columns []BoardColumn `json:"columns"`
}

type BoardColumn struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Position int    `json:"position"`
	Todos    []Todo `json:"todos,omitempty"`
}

var defaultColumns = []BoardColumn{
	{ID: "todo", Title: "To do", Position: 0},
	{ID: "in_progress", Title: "In progress", Position: 1},
	{ID: "done", Title: "Done", Position: 2},
}
