package adminportal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type HealthClock interface {
	Now() time.Time
	Ticks(context.Context, time.Duration) <-chan time.Time
}

type systemHealthClock struct{}

func (systemHealthClock) Now() time.Time { return time.Now() }
func (systemHealthClock) Ticks(ctx context.Context, interval time.Duration) <-chan time.Time {
	out := make(chan time.Time)
	go func() {
		defer close(out)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case tick := <-ticker.C:
				select {
				case out <- tick:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}

type Health struct {
	path  string
	clock HealthClock
}

func NewHealth(path string, clock HealthClock) *Health {
	if clock == nil {
		clock = systemHealthClock{}
	}
	return &Health{path: path, clock: clock}
}

func (h *Health) Run(ctx context.Context, evaluate func(context.Context) (string, string)) {
	var lastStatus, lastReason string
	var lastWrite time.Time
	write := func(now time.Time) {
		status, reason := evaluate(ctx)
		if status == lastStatus && reason == lastReason && now.Sub(lastWrite) < 30*time.Second {
			return
		}
		if h.publish(now, status, reason) == nil {
			lastStatus, lastReason, lastWrite = status, reason, now
		}
	}
	write(h.clock.Now())
	ticks := h.clock.Ticks(ctx, 5*time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case now, ok := <-ticks:
			if !ok {
				return
			}
			write(now)
		}
	}
}

func (h *Health) publish(now time.Time, status, reason string) (result error) {
	data, err := json.Marshal(struct {
		Version   int       `json:"version"`
		CheckedAt time.Time `json:"checked_at"`
		Status    string    `json:"status"`
		Reason    string    `json:"reason"`
	}{1, now.UTC(), status, reason})
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(h.path), ".health-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if err = file.Chmod(0640); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), h.path)
}

func (p *Portal) EvaluateHealth(ctx context.Context) (string, string) {
	causes := readHolds(p.config.HoldsDir)
	if p.deps.Keys == nil || !p.deps.Keys.Usable() {
		causes["keys"] = true
	}
	if p.deps.Ready == nil {
		causes["database"] = true
	} else {
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := p.deps.Ready(bounded)
		cancel()
		if err != nil {
			causes["database"] = true
		}
	}
	status, reason := selectHealth(causes)
	if p.deps.Metrics != nil {
		value := 0.0
		if status == "ok" {
			value = 1
		}
		p.deps.Metrics.Observe("trachuan_admin_ready", nil, value)
	}
	return status, reason
}

func selectHealth(causes map[string]bool) (string, string) {
	order := [...]struct{ reason, status string }{
		{"configuration", "failed"},
		{"socket", "failed"},
		{"database", "failed"},
		{"keys", "failed"},
		{"holds", "failed"},
		{"connector_secret", "failed"},
		{"restore", "held"},
		{"operator", "held"},
		{"deploy", "held"},
	}
	for _, entry := range order {
		if causes[entry.reason] {
			return entry.status, entry.reason
		}
	}
	return "ok", "ready"
}
