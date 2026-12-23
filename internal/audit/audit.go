// Package audit records security-relevant changes: who did what, to what, and when.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"alur.work/v2/internal/audit/auditdb"
)

// DBTX is satisfied by a pool and by a transaction.
type DBTX = auditdb.DBTX

// Record writes one entry. Call it with the transaction of the change itself so
// the entry exists exactly when the change does.
func Record(ctx context.Context, q DBTX, workspace, actor uuid.UUID, action, targetType, targetID string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return auditdb.New(q).Insert(ctx, auditdb.InsertParams{
		ID: uuid.New(), WorkspaceID: workspace, ActorID: uuid.NullUUID{UUID: actor, Valid: actor != uuid.Nil},
		Action: action, TargetType: targetType, TargetID: targetID, Detail: raw,
	})
}

// RecordOperator writes what an operator did outside any workspace, or that the second factor was set aside.
func RecordOperator(ctx context.Context, q DBTX, actor uuid.UUID, action string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return auditdb.New(q).InsertOperator(ctx, auditdb.InsertOperatorParams{
		ID: uuid.New(), ActorID: uuid.NullUUID{UUID: actor, Valid: actor != uuid.Nil}, Action: action, Detail: raw,
	})
}
