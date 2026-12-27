package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type updateHost struct {
	version    string
	executable func() (string, error)
	enabled    func() bool
	check      func(context.Context) (*release, error)
}

func newUpdater() *updater {
	var version string
	if !mygo.IsDev() {
		version = mygo.App.Version()
	}
	return &updater{
		host:  updateHost{version: version, executable: os.Executable, enabled: mygo.Updater.Enabled, check: checkRelease},
		delay: 15 * time.Second, interval: 24 * time.Hour, now: time.Now, onResume: mygo.Power.OnResume,
	}
}

func normalizeVersion(version string) string {
	return strings.TrimPrefix(strings.TrimSpace(version), "v")
}

func (h updateHost) availability(initial bool) error {
	if normalizeVersion(h.version) == "" {
		return errors.New("开发构建不支持自动更新")
	}
	exe, err := h.executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return errors.New("无法确认程序所在位置，无法原地更新")
	}
	if name := filepath.Base(exe); !strings.EqualFold(name, portableName) {
		return fmt.Errorf("当前文件名为 %s，请改回 %s 后再更新", name, portableName)
	}
	dir := filepath.Dir(exe)
	backup := inspectBackup(dir, h.version)
	if backup != noBackup && !(initial && backup == ownBackup) {
		return sharedDirectory
	}
	if !portableList(dir, true) || !safeLeftovers(dir) {
		return sharedDirectory
	}
	// MyGo checks the parent of the install directory on Windows.
	// The portable executable's own directory must also be writable.
	if !h.enabled() || !canWriteUpdate(dir) {
		return errors.New("当前目录不可写，无法原地更新")
	}
	return nil
}

func canWriteUpdate(directory string) bool {
	probe, err := os.CreateTemp(directory, ".update-*")
	if err != nil {
		return false
	}
	closeErr := probe.Close()
	return os.Remove(probe.Name()) == nil && closeErr == nil
}

type updatePhase int

const (
	updateIdle updatePhase = iota
	updateUnavailable
	updateChecking
	updateCurrent
	updateAvailable
	updateInstalling
	updateReady
	updateFailed
)

type updateState struct {
	phase             updatePhase
	message           string
	pending           *release
	hidden            bool
	downloaded, total int64
}

type release struct {
	version string
	install func(context.Context, func(downloaded, total int64)) error
}

func checkRelease(ctx context.Context) (*release, error) {
	up, err := mygo.Updater.Check(ctx)
	if up == nil || err != nil {
		return nil, err
	}
	return &release{version: up.Version, install: up.Install}, nil
}

// A release marked latest can still carry a malformed or prerelease manifest.
var stableVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func (h updateHost) checkStable(ctx context.Context) (*release, error) {
	rel, err := h.check(ctx)
	if err != nil || rel == nil {
		return nil, err
	}
	if !stableVersion.MatchString(rel.version) {
		return nil, fmt.Errorf("invalid manifest version %q", rel.version)
	}
	if mygo.CompareUpdateVersions(rel.version, normalizeVersion(h.version)) <= 0 {
		return nil, nil
	}
	return rel, nil
}

type updater struct {
	host            updateHost
	delay, interval time.Duration
	now             func() time.Time
	onResume        func(func()) func()

	state   *ui.Signal[updateState]
	post    func()
	stop    func()
	ctx     context.Context
	timer   *time.Timer
	workers sync.WaitGroup

	// Guard transitions from the UI, timer, wake listener and workers.
	mu             sync.Mutex
	latest         updateState
	posted         bool
	autoRelaunch   bool
	initialStarted bool
	lastCheck      time.Time
	dismissed      string
}

func (u *updater) start(onReady func()) {
	if err := u.host.availability(true); err != nil {
		u.latest = updateState{phase: updateUnavailable, message: err.Error()}
	}
	u.state = ui.NewSignal(u.latest)
	if u.latest.phase == updateUnavailable {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.ctx = ctx
	window := ui.Current()
	u.post = func() { window.Post(func() { u.syncUI(onReady) }) }
	u.timer = time.NewTimer(u.delay)
	off := u.onResume(func() { u.check(resumeCheck) })
	u.workers.Go(func() {
		defer u.timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-u.timer.C:
				u.check(scheduledCheck)
			}
		}
	})
	u.stop = sync.OnceFunc(func() {
		off()
		u.mu.Lock()
		cancel()
		u.mu.Unlock()
		u.workers.Wait()
	})
	ui.OnCleanup(u.stop)
}

// Coalesce progress while the window is busy. Workers never wait for the UI.
// The caller holds mu.
func (u *updater) publish(next updateState) {
	u.latest = next
	if !u.posted && u.ctx.Err() == nil {
		u.posted = true
		u.post()
	}
}

func (u *updater) syncUI(onReady func()) {
	if u.ctx.Err() != nil {
		return
	}
	u.mu.Lock()
	state := u.latest
	restart := u.autoRelaunch
	u.autoRelaunch = false
	u.posted = false
	u.mu.Unlock()
	u.state.Set(state)
	if restart {
		onReady()
	}
	if state.phase == updateUnavailable {
		u.stop()
	}
}

type checkReason int

const (
	manualCheck checkReason = iota
	scheduledCheck
	resumeCheck
)

// Recheck on the worker in case the executable moved or permissions changed.
func (u *updater) available() bool {
	if err := u.host.availability(false); err != nil {
		u.mu.Lock()
		next := u.latest
		next.phase, next.message = updateUnavailable, err.Error()
		u.publish(next)
		u.mu.Unlock()
		return false
	}
	return u.ctx.Err() == nil
}

func (u *updater) check(reason checkReason) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest.phase == updateUnavailable || u.ctx.Err() != nil {
		return
	}
	if reason == scheduledCheck {
		u.initialStarted = true
		u.timer.Reset(u.interval)
	}
	if u.latest.phase == updateChecking || u.latest.phase == updateInstalling || u.latest.phase == updateReady {
		return
	}
	if reason == resumeCheck {
		if !u.initialStarted || u.lastCheck.IsZero() {
			return
		}
		// Wall time includes time asleep and detects a clock set back.
		elapsed := u.now().Round(0).Sub(u.lastCheck)
		if elapsed >= 0 && elapsed < u.interval {
			return
		}
		u.timer.Reset(u.interval)
	}
	previous := u.latest
	checking := updateState{phase: updateChecking}
	if reason != manualCheck && previous.pending != nil {
		checking.pending, checking.hidden, checking.message = previous.pending, previous.hidden, previous.message
	}
	u.publish(checking)
	u.workers.Go(func() {
		if !u.available() {
			return
		}
		rel, err := u.host.checkStable(u.ctx)
		u.mu.Lock()
		defer u.mu.Unlock()
		u.lastCheck = u.now().Round(0)
		if err != nil && reason != manualCheck {
			u.publish(previous)
		} else if err != nil {
			u.publish(updateState{phase: updateFailed, message: "检查更新失败 · " + updateError(err)})
		} else if rel != nil {
			if reason == manualCheck || mygo.CompareUpdateVersions(rel.version, u.dismissed) > 0 {
				u.dismissed = ""
			}
			u.publish(updateState{phase: updateAvailable, pending: rel, hidden: u.dismissed != ""})
		} else {
			u.publish(updateState{phase: updateCurrent, message: "已是最新版本"})
		}
	})
}

func (st updateState) canInstall() bool {
	return st.pending != nil && (st.phase == updateAvailable || st.phase == updateFailed)
}

func (u *updater) dismiss() {
	// Unavailable stops the worker, so this dismissal is local to the UI.
	if state := u.state.Peek(); state.phase == updateUnavailable {
		state.hidden = true
		u.state.Set(state)
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest.canInstall() && u.latest.pending == u.state.Peek().pending {
		next := u.latest
		u.dismissed = next.pending.version
		next.hidden = true
		u.publish(next)
	}
}

func (u *updater) install() {
	u.mu.Lock()
	defer u.mu.Unlock()
	rel := u.latest.pending
	if !u.latest.canInstall() || rel != u.state.Peek().pending || u.ctx.Err() != nil {
		return
	}
	u.dismissed = ""
	u.publish(updateState{phase: updateInstalling, pending: rel})
	u.workers.Go(func() {
		if !u.available() {
			return
		}
		err := rel.install(u.ctx, u.progress)
		u.mu.Lock()
		defer u.mu.Unlock()
		if err != nil {
			u.publish(updateState{phase: updateFailed, pending: rel, message: "更新失败 · " + updateError(err)})
		} else {
			u.autoRelaunch = true
			u.publish(updateState{phase: updateReady, pending: rel})
		}
	})
}

func (u *updater) progress(downloaded, total int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	next := u.latest
	// A delta may fall back to a full download and restart at zero.
	if total == next.total && downloaded >= next.downloaded {
		if total > 0 && downloaded*100/total == next.downloaded*100/total {
			return
		}
		if total <= 0 && next.downloaded > 0 && downloaded-next.downloaded < 128<<10 {
			return
		}
	}
	next.downloaded, next.total = downloaded, total
	u.publish(next)
}

func updateError(err error) string {
	detail := err.Error()
	log.Printf("更新诊断 %q", detail)
	var network net.Error
	switch {
	case errors.Is(err, os.ErrPermission):
		return "没有写入权限，请检查程序所在目录"
	// MyGo returns plain errors for stalled downloads and header timeouts.
	case strings.Contains(detail, "no response within"), strings.Contains(detail, "download stalled"), strings.Contains(detail, "deadline exceeded"):
		return "网络请求超时，请稍后重试"
	case errors.As(err, &network):
		if network.Timeout() {
			return "网络请求超时，请稍后重试"
		}
		return "无法连接更新服务，请检查网络"
	case strings.Contains(detail, "manifest"), strings.Contains(detail, "json"), strings.Contains(detail, "signature2"):
		return "更新信息无效，请稍后重试"
	case strings.Contains(detail, "not signed"), strings.Contains(detail, "signature"), strings.Contains(detail, "update archive"):
		return "更新包校验失败，请重新下载"
	case strings.Contains(detail, "downloading:"), strings.Contains(detail, "downloaded "):
		return "下载中断，请检查网络后重试"
	}
	return "请稍后重试"
}
