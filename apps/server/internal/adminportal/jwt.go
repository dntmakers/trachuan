package adminportal

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"danny.vn/trachuan/apps/server/internal/accountemail"
	"danny.vn/trachuan/apps/server/internal/adminjwks"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type Identity struct {
	Issuer, Audience, Subject, Email, Actor string
	Expires                                 time.Time
}

type identityKey struct{}

func IdentityFromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	return identity, ok
}

func (p *Portal) verify(r *http.Request) (Identity, string) {
	headers := r.Header.Values("Cf-Access-Jwt-Assertion")
	if len(headers) == 0 {
		return Identity{}, "missing"
	}
	if len(headers) != 1 || headers[0] == "" || strings.ContainsAny(headers[0], ", \t\r\n") {
		return Identity{}, "invalid"
	}
	token, err := jwt.ParseSigned(headers[0], []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(token.Headers) != 1 || token.Headers[0].KeyID == "" {
		return Identity{}, "invalid"
	}
	if p.deps.Keys == nil {
		return Identity{}, "keys_unavailable"
	}
	key, err := p.deps.Keys.Key(token.Headers[0].KeyID)
	if errors.Is(err, adminjwks.ErrUnknownKey) {
		return Identity{}, "unknown_kid"
	}
	if err != nil || key == nil {
		return Identity{}, "keys_unavailable"
	}
	var claims struct {
		jwt.Claims
		Email string `json:"email"`
		Type  string `json:"type"`
	}
	if token.Claims(key, &claims) != nil {
		return Identity{}, "invalid"
	}
	now := p.deps.Clock()
	issuer := "https://" + p.config.TeamDomain
	email, err := accountemail.Parse(claims.Email)
	if err != nil || email != p.config.OwnerEmail || claims.Issuer != issuer || claims.Subject == "" || claims.Type != "app" || claims.IssuedAt == nil || claims.Expiry == nil {
		return Identity{}, "invalid"
	}
	issued, expires := claims.IssuedAt.Time(), claims.Expiry.Time()
	if !expires.After(issued) || expires.Sub(issued) > 16*time.Minute || issued.After(now.Add(30*time.Second)) || !expires.After(now.Add(-30*time.Second)) || (claims.NotBefore != nil && claims.NotBefore.Time().After(now.Add(30*time.Second))) {
		return Identity{}, "invalid"
	}
	found := false
	for _, aud := range claims.Audience {
		if aud == p.config.Audience {
			found = true
		}
	}
	if !found {
		return Identity{}, "invalid"
	}
	return Identity{Issuer: issuer, Audience: p.config.Audience, Subject: claims.Subject, Email: email, Actor: "access:" + p.config.TeamDomain + "/" + claims.Subject, Expires: expires}, "accepted"
}
