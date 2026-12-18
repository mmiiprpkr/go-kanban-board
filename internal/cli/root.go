package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type app struct {
	baseURL string
	token   string
	client  *http.Client
}

func NewRoot() *cobra.Command {
	baseURL := os.Getenv("TODO_API_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	application := &app{baseURL: baseURL, client: &http.Client{Timeout: 15 * time.Second}}

	root := &cobra.Command{
		Use:           "todo",
		Short:         "Manage your Kanban Todo board",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if envURL := os.Getenv("TODO_API_URL"); envURL != "" && !cmd.Flags().Changed("base-url") {
				application.baseURL = envURL
			}
			if !strings.HasPrefix(application.baseURL, "http://") && !strings.HasPrefix(application.baseURL, "https://") {
				return errors.New("--base-url must start with http:// or https://")
			}
			return nil
		},
	}
	root.PersistentFlags().StringVar(&application.baseURL, "base-url", application.baseURL, "Todo API URL (or TODO_API_URL)")
	root.PersistentFlags().StringVar(&application.token, "token", "", "Bearer token override (or TODO_API_TOKEN)")
	root.AddCommand(newAuthCommand(application), newBoardCommand(application), newColumnsCommand(application), newTodosCommand(application), newLogoutCommand(application))
	return root
}

func newAuthCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "auth", Short: "Register or log in"}
	for _, action := range []string{"register", "login"} {
		action := action
		cmd := &cobra.Command{
			Use:   action,
			Short: action + " and remember your token",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				email, _ := cmd.Flags().GetString("email")
				if strings.TrimSpace(email) == "" {
					return errors.New("--email is required")
				}
				password, err := readPassword("Password: ")
				if err != nil {
					return err
				}
				var result struct {
					Token string `json:"token"`
					User  any    `json:"user"`
				}
				if err := a.request(cmd.Context(), http.MethodPost, "/auth/"+action, map[string]string{"email": email, "password": password}, false, &result); err != nil {
					return err
				}
				if result.Token == "" {
					return errors.New("API response did not include a token")
				}
				if err := saveToken(a.baseURL, result.Token); err != nil {
					return fmt.Errorf("signed in, but could not save token: %w", err)
				}
				return printJSON(cmd.OutOrStdout(), map[string]any{"user": result.User, "token_saved": true})
			},
		}
		cmd.Flags().String("email", "", "Account email")
		command.AddCommand(cmd)
	}
	return command
}

func newBoardCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "board",
		Short: "Show the current user's board",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var result any
			if err := a.request(cmd.Context(), http.MethodGet, "/board", nil, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newColumnsCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "columns", Short: "Manage board columns"}
	command.AddCommand(&cobra.Command{
		Use: "list", Short: "List columns", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var result any
			if err := a.request(cmd.Context(), http.MethodGet, "/columns", nil, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	})
	command.AddCommand(&cobra.Command{
		Use: "create <title>", Short: "Create a board column", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var result any
			if err := a.request(cmd.Context(), http.MethodPost, "/columns", map[string]string{"title": args[0]}, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	})
	return command
}

func newTodosCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "todos", Short: "Manage todo cards"}
	command.AddCommand(&cobra.Command{
		Use: "list", Short: "List todo cards", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var result any
			if err := a.request(cmd.Context(), http.MethodGet, "/todos", nil, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	})
	create := &cobra.Command{
		Use: "create <title>", Short: "Create a todo card", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			description, _ := cmd.Flags().GetString("description")
			column, _ := cmd.Flags().GetString("column")
			body := map[string]string{"title": args[0], "description": description}
			if column != "" {
				body["column"] = column
			}
			var result any
			if err := a.request(cmd.Context(), http.MethodPost, "/todos", body, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	}
	create.Flags().String("description", "", "Card description")
	create.Flags().String("column", "", "Destination column ID (defaults to first column)")
	command.AddCommand(create)
	move := &cobra.Command{
		Use: "move <todo-id> <column-id>", Short: "Move a card to another column", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			position, _ := cmd.Flags().GetInt("position")
			if position < -1 {
				return errors.New("--position must be zero or greater")
			}
			body := map[string]any{"column": args[1]}
			if position >= 0 {
				body["position"] = position
			}
			var result any
			if err := a.request(cmd.Context(), http.MethodPatch, "/todos/"+args[0]+"/move", body, true, &result); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), result)
		},
	}
	move.Flags().Int("position", -1, "Zero-based position in the destination column")
	command.AddCommand(move)
	return command
}

func newLogoutCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use: "logout", Short: "Revoke the current session and forget its token", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.request(cmd.Context(), http.MethodPost, "/auth/logout", nil, true, nil); err != nil {
				return err
			}
			if err := forgetToken(a.baseURL); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Logged out; saved token removed.")
			return nil
		},
	}
}

func (a *app) request(ctx context.Context, method, path string, body any, authenticated bool, output any) error {
	var encoded []byte
	var err error
	if body != nil {
		encoded, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.baseURL, "/")+path, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if authenticated {
		token := a.token
		if token == "" {
			token = os.Getenv("TODO_API_TOKEN")
		}
		if token == "" {
			token = loadToken(a.baseURL)
		}
		if token == "" {
			return errors.New("no saved token; run `todo auth login --email you@example.com` first")
		}
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var detail any
		if json.Unmarshal(responseBody, &detail) != nil {
			detail = strings.TrimSpace(string(responseBody))
		}
		return fmt.Errorf("API returned %s: %v", response.Status, detail)
	}
	if output != nil && len(responseBody) > 0 {
		if err := json.Unmarshal(responseBody, output); err != nil {
			return fmt.Errorf("decode API response: %w", err)
		}
	}
	return nil
}

func printJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func readPassword(prompt string) (string, error) {
	if password := os.Getenv("TODO_API_PASSWORD"); password != "" {
		return password, nil
	}
	fmt.Fprint(os.Stderr, prompt)
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password from terminal: %w", err)
	}
	return string(password), nil
}
