package adminportal

import (
	"context"
	"crypto/rsa"
	"errors"
	"net/http"
	"regexp"
	"time"

	"danny.vn/trachuan/apps/server/internal/accountemail"
)

type Config struct {
	Host, TeamDomain, Audience, OwnerEmail, HoldsDir, Socket string
}

type KeyProvider interface {
	Key(string) (*rsa.PublicKey, error)
	Usable() bool
}

type Observer interface {
	Observe(name string, labels map[string]string, value float64)
}

type Dependencies struct {
	Pages      http.Handler
	Stylesheet []byte
	Keys       KeyProvider
	Ready      func(context.Context) error
	Clock      func() time.Time
	Metrics    Observer
}

type Portal struct {
	config    Config
	deps      Dependencies
	admission chan struct{}
}

func (p *Portal) Server() *http.Server {
	return &http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 16 << 10}
}

func New(config Config, deps Dependencies) (*Portal, error) {
	teamPattern := regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com$`)
	email, err := accountemail.Parse(config.OwnerEmail)
	if err != nil || email != config.OwnerEmail || config.Host == "" || !teamPattern.MatchString(config.TeamDomain) || config.Audience == "" {
		return nil, errors.New("invalid admin configuration")
	}
	if config.HoldsDir == "" {
		config.HoldsDir = "/srv/trachuan/state/holds"
	}
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	return &Portal{config: config, deps: deps, admission: make(chan struct{}, 4)}, nil
}
