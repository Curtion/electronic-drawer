package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Store uses the current user's configuration directory unless a directory
// is supplied explicitly, e.g. by an isolated application test.
type Store struct{ Dir string }

func (s Store) path(name string) (string, error) {
	dir := s.Dir
	if dir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "ElectronicDrawer")
	}
	return filepath.Join(dir, name), nil
}

func (s Store) Load() (Connection, error) {
	path, err := s.path("connection.json")
	if err != nil {
		return Connection{}, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Connection{}, nil
	}
	if err != nil {
		return Connection{}, err
	}
	var c Connection
	if err = json.Unmarshal(b, &c); err != nil {
		return Connection{}, err
	}
	_, err = c.StringForDriver()
	return c, err
}

func (s Store) Save(c Connection) error {
	if _, err := c.StringForDriver(); err != nil {
		return err
	}
	return s.save("connection.json", c)
}

const DefaultHTTPPort = 17654

type preferences struct {
	HTTPPort uint16 `json:"http_port"`
}

func (s Store) LoadHTTPPort(fallback uint16) (uint16, error) {
	path, err := s.path("preferences.json")
	if err != nil {
		return fallback, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	var prefs preferences
	if json.Unmarshal(b, &prefs) != nil || prefs.HTTPPort == 0 {
		return fallback, errors.New("无效的 HTTP 端口")
	}
	return prefs.HTTPPort, nil
}

func (s Store) SaveHTTPPort(port uint16) error {
	if port == 0 {
		return errors.New("无效的 HTTP 端口")
	}
	return s.save("preferences.json", preferences{HTTPPort: port})
}

func (s Store) save(name string, data any) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
