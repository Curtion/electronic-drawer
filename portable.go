package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const portableName = "electronic-drawer.exe"

var sharedDirectory = errors.New("更新文件冲突，请将 " + portableName + " 单独移到新的可写文件夹后重新打开")

// MyGo owns every entry named in .mygo-files. A standalone download has
// no list yet, and our single-file archive lists only the executable.
func portableList(dir string, optional bool) bool {
	return portableListFile(filepath.Join(dir, ".mygo-files"), optional)
}

func portableListFile(path string, optional bool) bool {
	data, err := readMetadata(path)
	if err != nil {
		return optional && errors.Is(err, os.ErrNotExist)
	}
	name := strings.TrimSuffix(strings.TrimSuffix(data, "\n"), "\r")
	return strings.EqualFold(name, portableName)
}

func readMetadata(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return "", sharedDirectory
	}
	data, err := os.ReadFile(path)
	return string(data), err
}

type backupState int

const (
	noBackup backupState = iota
	ownBackup
	inactiveBackup
	unsafeBackup
)

// MyGo only judges a backup marked for this version. Its first window
// confirms the update and removes the backup, after the UI is mounted.
func inspectBackup(dir, version string) backupState {
	prev := filepath.Join(dir, ".mygo-previous")
	info, err := os.Lstat(prev)
	if errors.Is(err, os.ErrNotExist) {
		return noBackup
	}
	if err != nil || !info.IsDir() {
		return unsafeBackup
	}
	mark, err := readMetadata(filepath.Join(prev, "update"))
	fields := strings.Fields(mark)
	if errors.Is(err, os.ErrNotExist) || len(fields) > 0 && fields[0] != version {
		return inactiveBackup
	}
	// MyGo discards unreadable or empty markers, including their directory.
	if err != nil || len(fields) == 0 || !portableList(dir, false) || !ownsBackup(prev) {
		return unsafeBackup
	}
	return ownBackup
}

func ownsBackup(prev string) bool {
	files, err := os.ReadDir(prev)
	if err != nil {
		return false
	}
	var exe, marker bool
	for _, file := range files {
		if !file.Type().IsRegular() {
			return false
		}
		switch file.Name() {
		case "update":
			marker = true
		case "started.lock":
		case ".mygo-files":
			if !portableList(prev, false) {
				return false
			}
		default:
			if !strings.EqualFold(file.Name(), portableName) {
				return false
			}
			exe = true
		}
	}
	return exe && marker
}

// App.Run performs rollback in the resolved directory and cleans up
// .<name>.old-<pid> in the launch directory before our first window.
func safePortableStart(exe, version string) bool {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return false
	}
	dir, launch := filepath.Dir(real), filepath.Dir(exe)
	backup := inspectBackup(dir, version)
	if backup == unsafeBackup || backup == ownBackup && !strings.EqualFold(filepath.Base(real), portableName) {
		return false
	}
	return safeLeftovers(dir) && (dir == launch || safeLeftovers(launch))
}

var oldEntry = regexp.MustCompile(`(?s)^\.(.+)\.old-[0-9]{1,10}$`)

func safeLeftovers(dir string) bool {
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, file := range files {
		name := file.Name()
		match := oldEntry.FindStringSubmatch(name)
		if strings.HasPrefix(name, ".mygo-previous.old-") {
			if match == nil || match[1] != "mygo-previous" || !file.IsDir() || !ownsBackup(filepath.Join(dir, name)) {
				return false
			}
			continue
		}
		if match == nil || strings.EqualFold(match[1], portableName) && file.Type().IsRegular() {
			continue
		}
		if match[1] != ".mygo-files" || !portableListFile(filepath.Join(dir, name), false) {
			return false
		}
	}
	return true
}
