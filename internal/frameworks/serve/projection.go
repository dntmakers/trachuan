package serve

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sort"
)

type projection struct {
	readable, reduced []int64
	allowed           map[int64]bool
	version           string
	licensedPath      bool
}

func (e *Engine) project(caller Caller) projection {
	p := projection{allowed: make(map[int64]bool)}
	handles := []string{}
	for _, v := range e.versions {
		readable := caller.Readable != nil && caller.Readable(v.info.Code, v.info.Access)
		p.allowed[v.id] = readable
		if readable {
			if e.recipe.Version == 4 && v.info.Access == "licensed" {
				p.licensedPath = true
			}
			p.readable = append(p.readable, v.id)
			handles = append(handles, v.handle)
		} else {
			p.reduced = append(p.reduced, v.id)
		}
	}
	sort.Strings(handles)
	raw, _ := json.Marshal(struct {
		Release string
		Handles []string
	}{e.release, handles})
	p.version = e.sign("frameworks-access", raw)
	return p
}

func (e *Engine) sign(domain string, raw []byte) string {
	mac := hmac.New(sha256.New, e.key)
	_, _ = mac.Write([]byte(domain + "\x00"))
	_, _ = mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (p projection) restrict(ids []int64) projection {
	p.readable, p.reduced = nil, nil
	for _, id := range ids {
		if p.allowed[id] {
			p.readable = append(p.readable, id)
		} else {
			p.reduced = append(p.reduced, id)
		}
	}
	return p
}
