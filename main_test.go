package main

import (
	"bytes"
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Curtion/electronic-drawer/internal/testdb"
	"github.com/egoist/mygo/ui"
)

type screen struct {
	*ui.Tester
	t *testing.T
}

func launch(t *testing.T, dir string) screen {
	t.Helper()
	return launchView(t, newTestApp(dir).view, 1280, 800)
}

func newTestApp(dir string) *app {
	a := newApp(dir)
	a.httpPort = 0
	return a
}

func launchView(t *testing.T, view func(), width, height float32) screen {
	t.Helper()
	tt := ui.NewTester(view, width, height)
	t.Cleanup(func() {
		defer tt.Close()
		if writes := tt.OwnedWrites(); len(writes) > 0 {
			t.Errorf("视图渲染期间写入了 signal: %v", writes)
		}
	})
	return screen{tt, t}
}

func (s screen) click(label string) {
	s.t.Helper()
	if err := s.Click(label); err != nil {
		s.t.Fatal(err)
	}
}

func (s screen) rightClick(label string) {
	s.t.Helper()
	if err := s.RightClick(label); err != nil {
		s.t.Fatal(err)
	}
}

func (s screen) fill(label, value string) {
	s.t.Helper()
	s.click(label)
	s.Key(ui.Cmd, ui.KeyA)
	if value == "" {
		s.Key(0, ui.KeyBackspace)
	} else {
		s.Type(value)
	}
}

func (s screen) expect(texts ...string) {
	s.t.Helper()
	for _, text := range texts {
		deadline := time.Now().Add(10 * time.Second)
		for !s.HasText(text) {
			if time.Now().After(deadline) {
				s.t.Fatalf("未看到 %q，界面为 %q", text, s.Texts())
			}
			s.Frame()
		}
	}
}

func TestFirstLaunchOffersBothConnectionForms(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://unused:unused@localhost:1/unused")
	s := launch(t, t.TempDir())
	s.expect("未连接", "AI 接入", "数据库连接", "PostgreSQL 连接串", "测试连接", "保存并连接")
	if _, ok := s.AccessByRole(ui.RoleButton, "设置"); !ok || s.HasText("检索与筛选") {
		t.Fatalf("未连库时应开放设置并隐藏库存导航，界面为 %q", s.Texts())
	}
	s.click("AI 接入")
	s.click("设置")
	s.click("分项填写")
	s.expect("主机", "端口", "数据库名", "用户名", "密码", "SSL 模式", "verify-full")
	s.fill("密码", "Secret123")
	if s.HasText("Secret123") {
		t.Fatal("密码没有遮盖")
	}
}

func TestSettingsWarnOnlyWhenRemoteConnectionAllowsPlaintext(t *testing.T) {
	const warning = "明文传输"
	s := launch(t, t.TempDir())
	s.expect("数据库连接")

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@192.168.1.10:5432/drawer")
	s.leave(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@192.168.1.10:5432/drawer?sslmode=disable")
	s.expect(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@192.168.1.10:5432/drawer?sslmode=prefer")
	s.expect(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@127.0.0.1:5432/drawer?sslmode=disable")
	s.leave(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@localhost:5432/drawer?sslmode=disable")
	s.leave(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@[::1]:5432/drawer?sslmode=disable")
	s.leave(warning)

	s.fill("PostgreSQL 连接串", "host=127.0.0.1,192.168.1.10 dbname=drawer user=pg sslmode=allow")
	s.expect(warning)

	s.fill("PostgreSQL 连接串", "postgresql://user:pass@192.168.1.10:5432/drawer?sslmode=require")
	s.leave(warning)

	s.click("分项填写")
	s.fill("主机", "192.168.1.10")
	s.leave(warning)

	s.click("SSL 模式")
	s.click("disable")
	s.expect(warning)

	s.fill("主机", "localhost")
	s.leave(warning)

	s.fill("主机", "::1")
	s.leave(warning)

	s.fill("主机", "[::1]")
	s.leave(warning)

	s.fill("主机", "[2001:db8::1]")
	s.expect(warning)

	s.fill("主机", "db.example.com")
	s.click("SSL 模式")
	s.click("prefer")
	s.expect(warning)

	s.click("SSL 模式")
	s.click("verify-ca")
	s.leave(warning)
}

func startRefusingTLSPG(t *testing.T) (int, *atomic.Bool) {
	t.Helper()
	sslRequest := []byte{0, 0, 0, 8, 0x04, 0xd2, 0x16, 0x2f}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var sawPlaintext atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			var header [8]byte
			if _, readErr := io.ReadFull(conn, header[:]); readErr == nil {
				if bytes.Equal(header[:], sslRequest) {
					_, _ = conn.Write([]byte{'N'})
					_ = conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
					var extra [1]byte
					if n, _ := conn.Read(extra[:]); n > 0 {
						sawPlaintext.Store(true)
					}
				} else {
					sawPlaintext.Store(true)
				}
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	return ln.Addr().(*net.TCPAddr).Port, &sawPlaintext
}

func startSelfSignedTLSPG(t *testing.T) (int, *atomic.Bool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var handshakeOK atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			var req [8]byte
			if _, readErr := io.ReadFull(conn, req[:]); readErr == nil {
				if _, writeErr := conn.Write([]byte{'S'}); writeErr == nil {
					tc := tls.Server(conn, tlsCfg)
					if tc.Handshake() == nil {
						handshakeOK.Store(true)
					}
					_ = tc.Close()
					continue
				}
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	return ln.Addr().(*net.TCPAddr).Port, &handshakeOK
}

func TestConnectionDefaultsToVerifyFullWhenSSLModeOmitted(t *testing.T) {
	for _, tc := range []struct {
		name string
		dsn  func(port int) string
	}{
		{"粘贴无sslmode的URL", func(p int) string { return fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test", p) }},
		{"粘贴无sslmode的键值连接串", func(p int) string { return fmt.Sprintf("host=127.0.0.1 port=%d dbname=test user=test", p) }},
		{"粘贴空sslmode的URL", func(p int) string { return fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test?sslmode=", p) }},
		{"粘贴空sslmode的键值连接串", func(p int) string { return fmt.Sprintf("host=127.0.0.1 port=%d dbname=test user=test sslmode=", p) }},
		{"粘贴空引号sslmode的键值连接串", func(p int) string { return fmt.Sprintf("host=127.0.0.1 port=%d dbname=test user=test sslmode=''", p) }},
		{"粘贴密码含问号的URL", func(p int) string { return fmt.Sprintf("postgresql://test:p?ss@127.0.0.1:%d/test", p) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, sawPlaintext := startRefusingTLSPG(t)
			s := launch(t, t.TempDir())
			s.fill("PostgreSQL 连接串", tc.dsn(port))
			s.click("测试连接")
			s.expect("TLS 握手失败", "sslmode=disable")
			if sawPlaintext.Load() {
				t.Fatalf("%s 发生了明文回退", tc.name)
			}
		})
	}

	t.Run("本机分项配置省略sslmode", func(t *testing.T) {
		port, sawPlaintext := startRefusingTLSPG(t)
		dir := t.TempDir()
		raw := fmt.Sprintf(`{"host":"127.0.0.1","port":"%d","database":"test","user":"test"}`, port)
		if err := os.WriteFile(filepath.Join(dir, "connection.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		s := launch(t, dir)
		s.expect("TLS 握手失败", "sslmode=disable")
		if sawPlaintext.Load() {
			t.Fatal("省略 sslmode 的本机分项配置发生了明文回退")
		}
	})

	t.Run("默认校验证书区别于require", func(t *testing.T) {
		port, handshakeOK := startSelfSignedTLSPG(t)
		s := launch(t, t.TempDir())
		s.fill("PostgreSQL 连接串", fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test", port))
		s.click("测试连接")
		s.expect("TLS 握手失败")
		if handshakeOK.Load() {
			t.Fatal("默认模式不应接受自签名证书")
		}

		s.fill("PostgreSQL 连接串", fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test?sslmode=require", port))
		s.click("测试连接")
		s.expect("连接失败")
		if !handshakeOK.Load() {
			t.Fatal("require 模式应完成自签名证书的 TLS 握手")
		}
	})
}

func TestConnectionFailureCanBeCorrectedAndRetried(t *testing.T) {
	dsn := testdb.New(t)
	s := launch(t, t.TempDir())
	s.fill("PostgreSQL 连接串", "postgres://tester:Secret123@127.0.0.1:1/test?sslmode=require")
	s.click("测试连接")
	s.expect("连接失败", "主机")
	if s.HasText("Secret123") {
		t.Fatal("错误泄露了密码")
	}
	s.click("显示凭据")
	s.expect("127.0.0.1:1/test")
	s.click("显示凭据")
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
}

func TestSavingConnectionOpensWorkspaceAndRestartsWithoutPrompt(t *testing.T) {
	dsn := testdb.New(t)
	dir := t.TempDir()
	t.Run("保存", func(t *testing.T) {
		s := launch(t, dir)
		s.fill("PostgreSQL 连接串", dsn)
		s.click("测试连接")
		s.expect("连接成功")
		s.click("保存并连接")
		s.expect("检索与筛选", "元件盒", "元器件库", "标签", "设置", "已连接")
		if s.HasText("分类管理") || s.HasText("大类") || s.HasText("子类") {
			t.Fatal("导航栏和检索页不应保留旧分类入口")
		}
		s.click("标签")
		s.expect("重命名 电阻", "重命名 磁珠")
	})
	t.Run("重启", func(t *testing.T) {
		s := launch(t, dir)
		s.expect("检索与筛选", "元件盒", "元器件库", "标签", "设置", "已连接")
		if s.HasText("保存并连接") {
			t.Fatal("保存后仍要求配置数据库")
		}
		s.click("设置")
		s.expect("数据库连接", "测试连接")
	})
}

func TestConnectionSettingsIgnorePostgresEnvironment(t *testing.T) {
	dsn := testdb.New(t)
	t.Setenv("DATABASE_URL", "postgres://bad:credentials@127.0.0.1:1/other")
	t.Setenv("PGSERVICE", "no_such_database_service")
	t.Setenv("PGOPTIONS", "-c invalid_option=on")
	s := launch(t, t.TempDir())
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
}

func TestConnectionURLAcceptsUserAndPasswordInTheQuery(t *testing.T) {
	u, err := url.Parse(testdb.New(t))
	if err != nil {
		t.Fatal("无效的测试连接串")
	}
	q := u.Query()
	q.Set("user", u.User.Username())
	password, _ := u.User.Password()
	q.Set("password", password)
	u.User = nil
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	s := launch(t, t.TempDir())
	s.fill("PostgreSQL 连接串", u.String())
	s.click("测试连接")
	s.expect("连接成功")
}

func workspace(t *testing.T) screen {
	t.Helper()
	dsn := testdb.New(t)
	s := launch(t, t.TempDir())
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
	s.click("保存并连接")
	s.expect("已连接", "设置")
	return s
}

func TestReconnectChecksChangedDetailsBeforeReplacingWorkingConnection(t *testing.T) {
	dsn := testdb.New(t)
	s := workspace(t)
	s.click("设置")
	s.click("分项填写")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("无效的测试连接串")
	}
	pass, _ := u.User.Password()
	s.fill("主机", u.Hostname())
	s.fill("端口", "0")
	s.fill("数据库名", strings.TrimPrefix(u.Path, "/"))
	s.fill("用户名", u.User.Username())
	s.fill("密码", pass)
	if mode := u.Query().Get("sslmode"); mode != "verify-full" {
		s.click("SSL 模式")
		s.click(cmp.Or(mode, "prefer"))
	}
	s.click("测试连接")
	s.expect("端口应为")
	s.fill("端口", cmp.Or(u.Port(), "5432"))
	s.click("测试连接")
	s.expect("连接成功")
	s.fill("用户名", "changed")
	if s.HasText("连接成功") {
		t.Fatal("修改配置后仍显示旧的测试结果")
	}
	s.click("粘贴连接串")
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
	s.click("保存并连接")
	s.leave("保存并连接")
	s.click("标签")
	s.expect("重命名 电阻")
}

func (s screen) leave(text string) {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for s.HasText(text) {
		if time.Now().After(deadline) {
			s.t.Fatalf("仍显示 %q，界面为 %q", text, s.Texts())
		}
		s.Frame()
	}
}

func TestStartupCanRetryAfterSavedSchemaDisappears(t *testing.T) {
	replacement := testdb.New(t)
	dir := t.TempDir()
	t.Run("原数据库", func(t *testing.T) {
		first := testdb.New(t)
		s := launch(t, dir)
		s.fill("PostgreSQL 连接串", first)
		s.click("测试连接")
		s.expect("连接成功")
		s.click("保存并连接")
		s.expect("已连接")
	}) // The original test schema is removed as this simulated session ends.
	s := launch(t, dir)
	s.expect("连接失败", "未连接", "设置", "数据库连接", "重试连接")
	s.click("重试连接")
	s.leave("正在连接")
	s.expect("连接失败")
	s.fill("PostgreSQL 连接串", replacement)
	s.click("测试连接")
	s.expect("连接成功")
	s.click("保存并连接")
	s.expect("已连接")
}
