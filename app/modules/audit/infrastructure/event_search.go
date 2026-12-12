package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lathief/RiskForge/app/modules/audit/application"
	"github.com/lathief/RiskForge/app/platform/database"
)

// EventSearch reads audit.events (RF-022).
type EventSearch struct {
	db *database.Manager
}

var _ application.EventReader = (*EventSearch)(nil)

func NewEventSearch(db *database.Manager) *EventSearch { return &EventSearch{db: db} }

type eventRow struct {
	ID            string    `db:"id"`
	Seq           int64     `db:"seq"`
	OccurredAt    time.Time `db:"occurred_at"`
	Action        string    `db:"action"`
	AggregateType string    `db:"aggregate_type"`
	AggregateID   string    `db:"aggregate_id"`
	ActorID       *string   `db:"actor_id"`
	ActorUsername *string   `db:"actor_username"`
	Data          string    `db:"data"`
}

// Every filter is a nullable parameter, so the statement text is fixed and all values are
// bound, never concatenated.
const eventWhere = ` WHERE ($1::text IS NULL OR e.action = $1::text)
	AND ($2::text IS NULL OR e.aggregate_type = $2::text)
	AND ($3::text IS NULL OR e.aggregate_id = $3::text)
	AND ($4::uuid IS NULL OR e.actor_id = $4::uuid)
	AND ($5::timestamptz IS NULL OR e.occurred_at >= $5::timestamptz)
	AND ($6::timestamptz IS NULL OR e.occurred_at < $6::timestamptz)`

func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func optionalTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func (r *EventSearch) Search(ctx context.Context, f application.EventFilter) ([]application.EventRecord, int64, string, error) {
	args := []any{optional(f.Action), optional(f.AggregateType), optional(f.AggregateID), optional(f.ActorID),
		optionalTime(f.From), optionalTime(f.To)}
	q := r.db.Querier(ctx)
	order := `e.occurred_at DESC, e.seq DESC`
	cmp := `<`
	if f.Order == application.OrderOldestFirst {
		order = `e.occurred_at ASC, e.seq ASC`
		cmp = `>`
	}
	const baseSelect = `SELECT e.id::text AS id, e.seq, e.occurred_at, e.action, e.aggregate_type, e.aggregate_id,
		        e.actor_id::text AS actor_id, u.username AS actor_username, e.data::text AS data
		   FROM audit.events e
		   LEFT JOIN identity.users u ON u.id = e.actor_id` + eventWhere

	var (
		totalCount int64
		rows       []eventRow
		hasMore    bool
	)
	if f.Cursor != "" {
		pos, hasPos, err := application.DecodeEventCursor(f.Cursor)
		if err != nil {
			return nil, 0, "", err
		}
		query := baseSelect
		qArgs := append([]any(nil), args...)
		if hasPos {
			query += ` AND (e.occurred_at, e.seq) ` + cmp + ` ($7::timestamptz, $8::bigint) ORDER BY ` + order + ` LIMIT $9`
			qArgs = append(qArgs, pos.OccurredAt, pos.Seq, f.PerPage+1)
		} else {
			query += ` ORDER BY ` + order + ` LIMIT $7`
			qArgs = append(qArgs, f.PerPage+1)
		}
		if err := q.Select(&rows, query, qArgs...); err != nil {
			return nil, 0, "", err
		}
		if len(rows) > f.PerPage {
			hasMore = true
			rows = rows[:f.PerPage]
		}
	} else {
		var total []int64
		if err := q.Select(&total, `SELECT COUNT(*) FROM audit.events e`+eventWhere, args...); err != nil {
			return nil, 0, "", err
		}
		totalCount = total[0]
		if err := q.Select(&rows,
			baseSelect+` ORDER BY `+order+` LIMIT $7 OFFSET $8`,
			append(args, f.PerPage, (f.Page-1)*f.PerPage)...); err != nil {
			return nil, 0, "", err
		}
		hasMore = int64((f.Page-1)*f.PerPage+len(rows)) < totalCount
	}

	out := make([]application.EventRecord, 0, len(rows))
	for _, row := range rows {
		data := map[string]any{}
		if err := json.Unmarshal([]byte(row.Data), &data); err != nil {
			return nil, 0, "", fmt.Errorf("audit event %s has unreadable data: %w", row.ID, err)
		}
		rec := application.EventRecord{
			ID: row.ID, Seq: row.Seq, OccurredAt: row.OccurredAt, Action: row.Action,
			AggregateType: row.AggregateType, AggregateID: row.AggregateID, Data: data,
		}
		if row.ActorID != nil {
			rec.ActorID = *row.ActorID
		}
		if row.ActorUsername != nil {
			rec.ActorUsername = *row.ActorUsername
		}
		out = append(out, rec)
	}
	var nextCursor string
	if hasMore && len(out) > 0 {
		last := out[len(out)-1]
		nextCursor = application.EncodeEventCursor(last.OccurredAt, last.Seq)
	}
	return out, totalCount, nextCursor, nil
}
