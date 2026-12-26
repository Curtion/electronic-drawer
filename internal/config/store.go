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

func (s Store) path() (string, error) {
	dir := s.Dir
	if dir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "ElectronicDrawer")
	}
	return filepath.Join(dir, "connection.json"), nil
}

func (s Store) Load() (Connection, error) {
	path, err := s.path()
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
	path, err := s.path()
	if err != nil {
		return err
	}
	if _, err = c.StringForDriver(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".connection-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
