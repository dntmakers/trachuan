package fixture

import (
	"bytes"
	"context"
	"errors"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

type linkEvidence struct {
	fixture   int
	completed time.Time
}

func hasEarlierLink(candidates []linkEvidence, reservation *recoveryRow) bool {
	for _, candidate := range candidates {
		if candidate.fixture < reservation.number && !candidate.completed.After(reservation.row.Reservation.StartedAt) {
			return true
		}
	}
	return false
}

func collectVerifiedRecoveryLinks(ctx context.Context, line manifestLine, row *recoveryRow, objects ObjectReader, proven map[string][]linkEvidence) error {
	if line.Outcome != "recorded" || line.Status != 200 || line.Route == ledger.RouteFragment {
		return nil
	}
	if line.MediaType != "text/html" {
		return nil
	}
	if objects == nil {
		return errors.New("missing object reader")
	}
	body, err := objects.Read(ctx, sgcache.Ref{SHA256: line.SHA256, Size: line.Size})
	if err != nil {
		return err
	}
	if !bytes.Contains(body, []byte("Singapore Statutes Online")) {
		return errors.New("recorded page missing site marker")
	}
	links := make(map[string]bool)
	collectLinks(links, line.URL, line.MediaType, body)
	evidence := linkEvidence{fixture: row.number, completed: row.row.Reservation.StartedAt.Add(row.row.Completion.Elapsed)}
	for link := range links {
		proven[link] = append(proven[link], evidence)
	}
	return nil
}
