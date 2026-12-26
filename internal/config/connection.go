package config

import (
	"cmp"
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Connection struct {
	DSN      string `json:"dsn,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	Database string `json:"database,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	SSLMode  string `json:"sslmode,omitempty"`
}

func (c Connection) StringForDriver() (string, error) {
	if raw := strings.TrimSpace(c.DSN); raw != "" {
		if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
			// Let pgx interpret host lists, escaping and query overrides. The
			// last occurrence wins, including an explicit sslmode or ssl=true.
			base, query, _ := splitURLQuery(raw)
			raw = base + "?sslmode=verify-full"
			if query != "" {
				raw += "&" + normalizeURLQuerySSLMode(query)
			}
			return raw, nil
		}
		if strings.Contains(raw, "=") {
			return normalizeKeywordSSLMode(raw), nil
		}
		return "", errors.New("请填写完整的 PostgreSQL 连接串")
	}
	host, db, user := strings.TrimSpace(c.Host), strings.TrimSpace(c.Database), strings.TrimSpace(c.User)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" || db == "" || user == "" {
		return "", errors.New("请填写主机、数据库名和用户名，或粘贴连接串")
	}
	port, err := strconv.ParseUint(strings.TrimSpace(c.Port), 10, 16)
	if err != nil || port == 0 {
		return "", errors.New("端口应为 1 到 65535 之间的整数")
	}
	sslMode := cmp.Or(strings.TrimSpace(c.SSLMode), "verify-full")
	u := url.URL{Scheme: "postgresql", Host: net.JoinHostPort(host, strconv.Itoa(int(port))), User: url.UserPassword(user, c.Password), Path: "/" + db, RawQuery: "sslmode=" + url.QueryEscape(sslMode)}
	return u.String(), nil
}

// splitURLQuery mirrors libpq/pgx URI scanning: only '/' ends the search for
// userinfo '@', so an unescaped '?' in a password is not mistaken for the query.
func splitURLQuery(raw string) (base, query string, hasQuery bool) {
	afterUserinfo := strings.Index(raw, "://") + 3
	if i := strings.IndexAny(raw[afterUserinfo:], "@/"); i >= 0 && raw[afterUserinfo+i] == '@' {
		afterUserinfo += i + 1
	}
	if q := strings.IndexByte(raw[afterUserinfo:], '?'); q >= 0 {
		idx := afterUserinfo + q
		return raw[:idx], raw[idx+1:], true
	}
	return raw, "", false
}

func normalizeURLQuerySSLMode(query string) string {
	parts := strings.Split(query, "&")
	for i, part := range parts {
		k, v, hasEq := strings.Cut(part, "=")
		if !hasEq || v != "" {
			continue
		}
		decoded, err := url.QueryUnescape(k)
		if k == "sslmode" || (err == nil && decoded == "sslmode") {
			parts[i] = "sslmode=verify-full"
		}
	}
	return strings.Join(parts, "&")
}

func normalizeKeywordSSLMode(raw string) string {
	var b strings.Builder
	b.WriteString("sslmode=verify-full ")
	i := 0
	for i < len(raw) {
		start := i
		for i < len(raw) && isASCIISpace(raw[i]) {
			i++
		}
		keyStart := i
		for i < len(raw) && raw[i] != '=' && !isASCIISpace(raw[i]) {
			i++
		}
		key := raw[keyStart:i]
		for i < len(raw) && isASCIISpace(raw[i]) {
			i++
		}
		if i >= len(raw) || raw[i] != '=' {
			b.WriteString(raw[start:])
			return b.String()
		}
		i++ // skip '='
		for i < len(raw) && isASCIISpace(raw[i]) {
			i++
		}
		valStart := i
		empty := false
		if i < len(raw) && raw[i] == '\'' {
			i++
			contentStart := i
			for i < len(raw) && raw[i] != '\'' {
				if raw[i] == '\\' && i+1 < len(raw) {
					i += 2
					continue
				}
				i++
			}
			if i >= len(raw) {
				b.WriteString(raw[start:])
				return b.String()
			}
			empty = i == contentStart
			i++
		} else {
			for i < len(raw) && !isASCIISpace(raw[i]) {
				if raw[i] == '\\' && i+1 < len(raw) {
					i += 2
					continue
				}
				i++
			}
			empty = i == valStart
		}
		if key == "sslmode" && empty {
			b.WriteString(raw[start:valStart])
			b.WriteString("verify-full")
		} else {
			b.WriteString(raw[start:i])
		}
	}
	return b.String()
}

func isASCIISpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// IgnorePostgresEnvironment runs at desktop startup, before pgx is used.
// pgxpool.ParseConfig implicitly fills omitted fields from libpq variables
// (including PGSERVICE and PGOPTIONS). Remove these only in our own process.
func IgnorePostgresEnvironment() {
	for _, key := range strings.Fields(`
  PGHOST PGPORT PGDATABASE PGUSER PGPASSWORD PGPASSFILE PGAPPNAME PGCONNECT_TIMEOUT
  PGSSLMODE PGSSLKEY PGSSLCERT PGSSLCERTMODE PGSSLSNI PGSSLROOTCERT PGSSLPASSWORD
  PGSSLNEGOTIATION PGTARGETSESSIONATTRS PGSERVICE PGSERVICEFILE PGTZ PGOPTIONS
  PGMINPROTOCOLVERSION PGMAXPROTOCOLVERSION PGCHANNELBINDING PGREQUIREAUTH
 `) {
		os.Unsetenv(key)
	}
}
