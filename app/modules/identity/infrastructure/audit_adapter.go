package infrastructure

import (
	"context"

	auditapp "github.com/lathief/RiskForge/app/modules/audit/application"
	"github.com/lathief/RiskForge/app/modules/identity/application"
)

// AuditLog writes identity events through the audit module's Recorder.
type AuditLog struct {
	recorder *auditapp.Recorder
}

var _ application.AuditTrail = (*AuditLog)(nil)

func NewAuditLog(recorder *auditapp.Recorder) *AuditLog {
	return &AuditLog{recorder: recorder}
}

func (a *AuditLog) Record(ctx context.Context, e application.AuditEvent) error {
	return a.recorder.Record(ctx, auditapp.Event{
		Action:        e.Action,
		AggregateType: e.AggregateType,
		AggregateID:   e.AggregateID,
		ActorID:       e.ActorID,
		Data:          e.Data,
	})
}
