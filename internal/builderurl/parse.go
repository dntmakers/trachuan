package builderurl

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

type Parts struct {
	Host     string
	Port     uint16
	User     string
	Password string
	Database string
	SSLMode  string
}

var errNotCanonical = errors.New("builder URL is not canonical")

func validSSLMode(mode string) bool {
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return true
	default:
		return false
	}
}

func format(parts Parts, extra url.Values) string {
	query := url.Values{}
	for k, vals := range extra {
		query[k] = append([]string(nil), vals...)
	}
	query.Set("sslmode", parts.SSLMode)
	out := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(parts.User, parts.Password),
		Path:   "/" + parts.Database,
	}
	if filepath.IsAbs(parts.Host) {
		query.Set("host", parts.Host)
		query.Set("port", strconv.Itoa(int(parts.Port)))
	} else {
		out.Host = net.JoinHostPort(parts.Host, strconv.Itoa(int(parts.Port)))
	}
	out.RawQuery = query.Encode()
	return out.String()
}

func Parse(raw string) (Parts, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" {
		return Parts{}, errNotCanonical
	}
	if u.User == nil || u.User.Username() == "" {
		return Parts{}, errors.New("builder URL missing user")
	}
	password, hasPassword := u.User.Password()
	if !hasPassword || password == "" {
		return Parts{}, errors.New("builder URL missing password")
	}
	database := strings.TrimPrefix(u.Path, "/")
	if !strings.HasPrefix(u.Path, "/") || database == "" || strings.ContainsRune(database, '/') {
		return Parts{}, errors.New("builder URL missing database")
	}
	query := u.Query()
	for k := range query {
		if k != strings.ToLower(k) {
			return Parts{}, fmt.Errorf("builder URL parameter %s must be lowercase", k)
		}
		switch k {
		case "service", "servicefile", "passfile", "user", "password", "dbname", "database":
			return Parts{}, fmt.Errorf("builder URL parameter %s not allowed", k)
		}
	}
	sslMode := query.Get("sslmode")
	if !validSSLMode(sslMode) {
		return Parts{}, errors.New("builder URL missing sslmode")
	}
	host, port, err := hostPort(u, query)
	if err != nil {
		return Parts{}, err
	}
	extra := url.Values{}
	for k, vals := range query {
		if k != "host" && k != "port" && k != "sslmode" {
			extra[k] = append([]string(nil), vals...)
		}
	}
	parts := Parts{Host: host, Port: port, User: u.User.Username(), Password: password, Database: database, SSLMode: sslMode}
	if format(parts, extra) != raw {
		return Parts{}, errNotCanonical
	}
	return parts, nil
}

func hostPort(u *url.URL, query url.Values) (string, uint16, error) {
	var host, port string
	if u.Host == "" {
		host, port = query.Get("host"), query.Get("port")
		if !filepath.IsAbs(host) || strings.ContainsRune(host, ',') {
			return "", 0, errors.New("builder URL invalid socket host")
		}
	} else {
		if strings.ContainsRune(u.Host, ',') || query.Has("host") || query.Has("port") {
			return "", 0, errors.New("builder URL invalid host")
		}
		var err error
		host, port, err = net.SplitHostPort(u.Host)
		if err != nil || host == "" {
			return "", 0, errors.New("builder URL missing port")
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return "", 0, errors.New("builder URL invalid port")
	}
	return host, uint16(number), nil
}
