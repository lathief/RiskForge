package infrastructure

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/lathief/RiskForge/app/modules/simulation/application"
	"github.com/lathief/RiskForge/app/platform/database"
)

type sampleRow struct {
	ID            string `db:"id"`
	ApplicationID string `db:"application_id"`
	ProductCode   string `db:"product_code"`
	FinalDecision string `db:"final_decision"`
	InputSnapshot string `db:"input_snapshot"`
}

// SampleSource loads historical decision runs read-only from decision.runs for portfolio backtesting.
type SampleSource struct {
	db *database.Manager
}

var _ application.SampleSource = (*SampleSource)(nil)

func NewSampleSource(db *database.Manager) *SampleSource {
	return &SampleSource{db: db}
}

func (s *SampleSource) LoadSamples(ctx context.Context, f application.HistoricalSampleFilter) ([]application.HistoricalSample, error) {
	var fromArg, toArg any
	if f.From != nil {
		fromArg = *f.From
	}
	if f.To != nil {
		toArg = *f.To
	}
	var rows []sampleRow
	err := s.db.Querier(ctx).Select(&rows,
		`SELECT id::text AS id, application_id, product_code, final_decision, input_snapshot::text AS input_snapshot
		   FROM decision.runs
		  WHERE product_code = $1
		    AND ($2::timestamptz IS NULL OR created_at >= $2::timestamptz)
		    AND ($3::timestamptz IS NULL OR created_at < $3::timestamptz)
		  ORDER BY created_at DESC, id DESC
		  LIMIT $4`,
		f.ProductCode, fromArg, toArg, f.Limit)
	if err != nil {
		return nil, err
	}

	out := make([]application.HistoricalSample, 0, len(rows))
	for _, row := range rows {
		dec := json.NewDecoder(bytes.NewReader([]byte(row.InputSnapshot)))
		dec.UseNumber()
		var input map[string]any
		if err := dec.Decode(&input); err != nil {
			return nil, fmt.Errorf("historical decision %s has unreadable input snapshot: %w", row.ID, err)
		}
		out = append(out, application.HistoricalSample{
			RunID:         row.ID,
			ApplicationID: row.ApplicationID,
			ProductCode:   row.ProductCode,
			FinalDecision: row.FinalDecision,
			Input:         input,
		})
	}
	return out, nil
}
