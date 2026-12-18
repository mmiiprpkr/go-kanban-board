package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func sessionPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "todo-api", "sessions.json"), nil
}

func loadToken(baseURL string) string {
	path, err := sessionPath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sessions := map[string]string{}
	if json.Unmarshal(data, &sessions) != nil {
		return ""
	}
	return sessions[strings.TrimRight(baseURL, "/")]
}

func saveToken(baseURL, token string) error {
	path, err := sessionPath()
	if err != nil {
		return err
	}
	sessions := readSessions(path)
	sessions[strings.TrimRight(baseURL, "/")] = token
	return writeSessions(path, sessions)
}

func forgetToken(baseURL string) error {
	path, err := sessionPath()
	if err != nil {
		return err
	}
	sessions := readSessions(path)
	delete(sessions, strings.TrimRight(baseURL, "/"))
	if len(sessions) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeSessions(path, sessions)
}

func readSessions(path string) map[string]string {
	sessions := map[string]string{}
	data, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(data, &sessions)
	}
	if sessions == nil {
		sessions = map[string]string{}
	}
	return sessions
}

func writeSessions(path string, sessions map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sessions, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "sessions-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return err
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		_ = os.Remove(temporaryPath)
		return err
	}
	return os.Chmod(path, 0o600)
}
