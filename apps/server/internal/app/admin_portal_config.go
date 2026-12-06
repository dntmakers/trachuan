package app

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"danny.vn/trachuan/apps/server/internal/accountemail"
	"danny.vn/trachuan/apps/server/internal/adminportal"
)

type adminConfig struct {
	enabled  bool
	allowAny bool
	database string
	portal   adminportal.Config
}

func loadAdminConfig() (adminConfig, error) {
	return loadAdminConfigFrom(os.ReadFile)
}

func loadAdminConfigFrom(readFile func(string) ([]byte, error)) (adminConfig, error) {
	var c adminConfig
	switch os.Getenv("SERVER_ADMIN_ENABLED") {
	case "", "false":
		return c, nil
	case "true":
		c.enabled = true
	default:
		return c, errors.New("invalid admin enabled setting")
	}
	switch os.Getenv("SERVER_ADMIN_ALLOW_ANY_EMAIL") {
	case "", "false":
	case "true":
		c.allowAny = true
	default:
		return c, errors.New("invalid admin recipient setting")
	}
	c.database = os.Getenv("SERVER_ADMIN_AUTH_DATABASE_URL")
	c.portal = adminportal.Config{Host: os.Getenv("SERVER_ADMIN_HOST"), Socket: os.Getenv("SERVER_ADMIN_SOCKET"), TeamDomain: os.Getenv("SERVER_ADMIN_ACCESS_TEAM_DOMAIN"), Audience: os.Getenv("SERVER_ADMIN_ACCESS_AUD"), HoldsDir: os.Getenv("SERVER_ADMIN_HOLDS_DIR")}
	owner, err := readFile("/run/secrets/server_admin_owner_email")
	if err != nil {
		return c, errors.New("invalid admin owner setting")
	}
	c.portal.OwnerEmail = strings.TrimSuffix(string(owner), "\n")
	hostPattern := regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	if c.database == "" || len(c.portal.Host) > 253 || !hostPattern.MatchString(c.portal.Host) || !filepath.IsAbs(c.portal.Socket) || filepath.Clean(c.portal.Socket) != c.portal.Socket || c.portal.Socket == "/" || strings.ContainsAny(c.portal.Socket, "\x00\n\r") || strings.TrimSpace(c.portal.Audience) != c.portal.Audience || c.portal.Audience == "" {
		return c, errors.New("invalid admin configuration")
	}
	teamPattern := regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com$`)
	email, err := accountemail.Parse(c.portal.OwnerEmail)
	if err != nil || email != c.portal.OwnerEmail || !teamPattern.MatchString(c.portal.TeamDomain) {
		return c, errors.New("invalid admin configuration")
	}
	return c, nil
}
