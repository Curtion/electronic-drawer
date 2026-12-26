// Package drawer is the desktop application's PostgreSQL-backed service.
package drawer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func connect(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("连接串格式错误，请检查端口和 SSL 模式")
	}
	conn := cfg.ConnConfig
	if conn.Host == "" || conn.User == "" || conn.Database == "" {
		return nil, errors.New("请检查连接串中的主机、用户名和数据库名")
	}
	cfg.ConnConfig.ConnectTimeout = 6 * time.Second
	cfg.HealthCheckPeriod = 30 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("无法创建数据库连接池")
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, connectionError(err)
	}
	return pool, nil
}

func TestConnection(ctx context.Context, dsn string) error {
	pool, err := connect(ctx, dsn)
	if err == nil {
		pool.Close()
	}
	return err
}

// AllowsRemotePlaintext reports whether dsn can connect without TLS to any
// non-loopback host, including primary or fallback candidates.
func AllowsRemotePlaintext(dsn string) bool {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return false
	}
	conn := cfg.ConnConfig
	if conn.TLSConfig == nil && isRemoteHost(conn.Host) {
		return true
	}
	for _, fb := range conn.Fallbacks {
		if fb.TLSConfig == nil && isRemoteHost(fb.Host) {
			return true
		}
	}
	return false
}

// AllowsRemotePlaintextHost reports whether connecting to host with sslMode
// allows plaintext traffic to a non-loopback host.
func AllowsRemotePlaintextHost(host, sslMode string) bool {
	if !isRemoteHost(strings.TrimSpace(host)) {
		return false
	}
	switch strings.TrimSpace(sslMode) {
	case "disable", "allow", "prefer":
		return true
	default:
		return false
	}
}

func isRemoteHost(host string) bool {
	if host == "" || strings.EqualFold(host, "localhost") {
		return false
	}
	if network, _ := pgconn.NetworkAddress(host, 5432); network == "unix" {
		return false
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.IsLoopback() {
		return false
	}
	return true
}

// Do not display pgx diagnostics verbatim. They can include credentials.
func connectionError(err error) error {
	var pg *pgconn.PgError
	var dns *net.DNSError
	switch {
	case errors.As(err, &pg):
		switch pg.Code {
		case "28P01", "28000":
			return errors.New("认证失败，请检查用户名、密码和数据库访问权限")
		case "3D000":
			return errors.New("数据库不存在，请检查数据库名")
		default:
			return errors.New("数据库拒绝连接，错误码 " + pg.Code)
		}
	case errors.Is(err, context.DeadlineExceeded) || pgconn.Timeout(err):
		return errors.New("连接超时，请检查网络和服务器状态")
	case errors.As(err, &dns):
		return errors.New("无法解析主机名，请检查地址或 DNS")
	case isTLSError(err):
		return errors.New("TLS 握手失败，请检查 SSL 模式和服务器证书；若服务端未启用 SSL，请改用 sslmode=disable")
	default:
		return errors.New("无法访问服务器，请检查主机、端口和网络")
	}
}

func isTLSError(err error) bool {
	var certVerifyErr *tls.CertificateVerificationError
	var recordHeaderErr tls.RecordHeaderError
	var alertErr tls.AlertError
	var unknownAuthErr x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalidErr x509.CertificateInvalidError
	var sysRootsErr x509.SystemRootsError
	if errors.As(err, &certVerifyErr) ||
		errors.As(err, &recordHeaderErr) ||
		errors.As(err, &alertErr) ||
		errors.As(err, &unknownAuthErr) ||
		errors.As(err, &hostErr) ||
		errors.As(err, &certInvalidErr) ||
		errors.As(err, &sysRootsErr) {
		return true
	}
	return hasTLSLeafError(err)
}

func hasTLSLeafError(err error) bool {
	if err == nil {
		return false
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range multi.Unwrap() {
			if hasTLSLeafError(child) {
				return true
			}
		}
		return false
	}
	if inner := errors.Unwrap(err); inner != nil {
		return hasTLSLeafError(inner)
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "tls") ||
		strings.Contains(lower, "ssl") ||
		strings.Contains(lower, "x509") ||
		strings.Contains(lower, "certificate")
}

type Service struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, dsn string) (*Service, error) {
	pool, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err = migrate(ctx, pool); err != nil {
		pool.Close()
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			if pg.Code == "3F000" {
				return nil, errors.New("找不到可用的 Schema，请检查数据库和访问权限")
			}
			return nil, fmt.Errorf("初始化数据库失败，请检查建表权限，错误码 %s", pg.Code)
		}
		return nil, connectionError(err)
	}
	return &Service{pool: pool}, nil
}

func (s *Service) Close() { s.pool.Close() }
