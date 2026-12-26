package drawer_test

import (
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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func TestRemoteDatabaseAllowsPlaintextAndFallbackModes(t *testing.T) {
	for _, dsn := range []string{
		"host=db.invalid dbname=test user=test sslmode=disable",
		"host=db.invalid dbname=test user=test sslmode=allow",
		"host=db.invalid dbname=test user=test sslmode=prefer",
		"host=127.0.0.1,db.invalid port=1 dbname=test user=test sslmode=prefer",
	} {
		err := drawer.TestConnection(t.Context(), dsn)
		if err == nil {
			t.Fatalf("不可达主机 %q 不应连接成功", dsn)
		}
		if strings.Contains(err.Error(), "TLS") {
			t.Errorf("远程非 SSL 配置 %q 应进入真实连接流程而非被 TLS 拦截，得到 %v", dsn, err)
		}
	}
}

func TestRefusedTLSConnectionGuidesUserToDisableSSL(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var req [8]byte
		if _, readErr := io.ReadFull(conn, req[:]); readErr == nil {
			_, _ = conn.Write([]byte{'N'})
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})

	addr := ln.Addr().(*net.TCPAddr)
	dsn := fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test?sslmode=verify-full", addr.Port)
	err = drawer.TestConnection(t.Context(), dsn)
	if err == nil || !strings.Contains(err.Error(), "TLS 握手失败") || !strings.Contains(err.Error(), "sslmode=disable") {
		t.Fatalf("服务端拒绝 TLS 时应提示排查证书或改用 sslmode=disable，得到 %v", err)
	}
}

func TestVerifyCACertificateFailureReportsTLSAndPlaintextWithTLSNamesDoesNot(t *testing.T) {
	t.Run("verify-ca校验证书失败提示TLS错误", func(t *testing.T) {
		port := startSelfSignedPG(t)
		dsn := fmt.Sprintf("postgresql://test:pass@127.0.0.1:%d/test?sslmode=verify-ca", port)
		err := drawer.TestConnection(t.Context(), dsn)
		if err == nil || !strings.Contains(err.Error(), "TLS 握手失败") {
			t.Fatalf("verify-ca 遇到不受信任证书时应提示 TLS 握手失败，得到 %v", err)
		}
	})

	t.Run("非SSL连接含tls标识的凭据被拒不应误报TLS错误", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()

		dsn := fmt.Sprintf("postgresql://tlsuser:pass@127.0.0.1:%d/tlsdb?sslmode=disable", port)
		err = drawer.TestConnection(t.Context(), dsn)
		if err == nil || strings.Contains(err.Error(), "TLS") || !strings.Contains(err.Error(), "无法访问服务器") {
			t.Fatalf("sslmode=disable 端口不可达时不应因用户名或库名含 tls 误报 TLS 错误，得到 %v", err)
		}
	})
}

func TestAllowsRemotePlaintextHandlesLoopbackAndLocalSockets(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want bool
	}{
		{"远程disable", "postgresql://u:p@192.168.1.10:5432/db?sslmode=disable", true},
		{"远程prefer", "postgresql://u:p@db.example.com:5432/db?sslmode=prefer", true},
		{"远程verify-full", "postgresql://u:p@192.168.1.10:5432/db?sslmode=verify-full", false},
		{"IPv4回环", "postgresql://u:p@127.0.0.1:5432/db?sslmode=disable", false},
		{"IPv6回环", "postgresql://u:p@[::1]:5432/db?sslmode=disable", false},
		{"Unix本地套接字", "host=/var/run/postgresql dbname=db user=u sslmode=verify-full", false},
		{"Windows本地套接字", `host=C:\pgsock dbname=db user=u sslmode=verify-full`, false},
	}
	for _, tc := range cases {
		if got := drawer.AllowsRemotePlaintext(tc.dsn); got != tc.want {
			t.Errorf("%s (%q): got %v, want %v", tc.name, tc.dsn, got, tc.want)
		}
	}
	for _, tc := range []struct {
		host, sslMode string
		want          bool
	}{
		{"192.168.1.10", "disable", true},
		{"[2001:db8::1]", "prefer", true},
		{"192.168.1.10", "verify-full", false},
		{"localhost", "disable", false},
		{"127.0.0.1", "disable", false},
		{"::1", "disable", false},
		{"[::1]", "disable", false},
		{"/var/run/postgresql", "disable", false},
		{`C:\pgsock`, "disable", false},
	} {
		if got := drawer.AllowsRemotePlaintextHost(tc.host, tc.sslMode); got != tc.want {
			t.Errorf("AllowsRemotePlaintextHost(%q, %q) = %v, want %v", tc.host, tc.sslMode, got, tc.want)
		}
	}
}

func startSelfSignedPG(t *testing.T) int {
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
	done := make(chan struct{})
	go func() {
		defer close(done)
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
					_ = tc.Handshake()
					_ = tc.Close()
					continue
				}
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	return ln.Addr().(*net.TCPAddr).Port
}

func TestOpeningSameDatabaseAgainPreservesSeededCategories(t *testing.T) {
	dsn := testdb.New(t)
	read := func() []drawer.Category {
		t.Helper()
		service, err := drawer.Open(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer service.Close()
		cats, err := service.Categories(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return cats
	}
	first := read()
	want := map[string]struct{ kind, label string }{
		"贴片电阻":   {"resistance", "精度"},
		"贴片陶瓷电容": {"capacitance", "耐压"},
		"功率电感":   {"inductance", "饱和电流"},
		"微控制器":   {"", "工作电压"},
		"整流二极管":  {"", "耐压"},
		"三极管":    {"", "类型"},
		"贴片 LED": {"", "颜色"},
		"无源晶振":   {"frequency", "负载电容"},
		"排针":     {"", "间距"},
	}
	roots := map[int64]string{}
	for _, c := range first {
		if c.ParentID == 0 {
			roots[c.ID] = c.Name
		}
	}
	for _, c := range first {
		spec, check := want[c.Name]
		if !check {
			continue
		}
		if roots[c.ParentID] == "" || c.DefaultKind != spec.kind {
			t.Errorf("分类层级或量纲错误：%+v", c)
		}
		for _, a := range c.Attributes {
			if a.Label == spec.label && a.Key != "" && len(a.Presets) > 0 {
				delete(want, c.Name)
			}
		}
	}
	if len(want) > 0 {
		t.Fatalf("缺少预置分类或模板：%v", want)
	}
	if !reflect.DeepEqual(read(), first) {
		t.Fatal("重新连接改变了已有分类、标识或模板")
	}
}
