package fixture

import (
	"context"
	"io"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type Fetcher interface {
	Fetch(context.Context, transport.Request) (transport.Response, error)
}
type Objects interface {
	Put(context.Context, []byte) (sgcache.Ref, error)
}
type Permission struct {
	Source      string   `json:"source"`
	Reviewed    string   `json:"reviewed"`
	TermsSHA256 string   `json:"terms_sha256"`
	Uses        []string `json:"uses"`
}
type Config struct {
	ID          string
	Extra       []string
	Resume      bool
	ClockSynced bool
	Permission  func() (Permission, error)
	Now         func() time.Time
	Gate        attempt.Gate
	Store       attempt.Store
	Fetcher     Fetcher
	Objects     Objects
	Manifest    io.Writer
	Recorded    map[int]Progress
	Session     string
}
type Progress struct {
	Done     bool
	Attempts int
}
type Result struct {
	Recorded, Attempts, Skipped int
	Stopped                     string
}
