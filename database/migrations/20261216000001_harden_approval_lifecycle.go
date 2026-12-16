package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261216000001HardenApprovalLifecycle struct{}

func (r *M20261216000001HardenApprovalLifecycle) Signature() string {
	return "20261216000001_harden_approval_lifecycle"
}

// Up strengthens maker-checker separation by pinning the draft creator (created_by) on
// approval.requests and adds the SUPERSEDED terminal status so older pending requests are
// closed automatically when a newer version of the same package is published.
func (r *M20261216000001HardenApprovalLifecycle) Up() error {
	for _, stmt := range []string{
		`ALTER TABLE approval.requests ADD COLUMN created_by UUID REFERENCES identity.users (id)`,
		`UPDATE approval.requests r
		    SET created_by = COALESCE(v.created_by, r.submitted_by)
		   FROM policy.policy_versions v
		  WHERE v.id = r.policy_version_id`,
		`ALTER TABLE approval.requests ALTER COLUMN created_by SET NOT NULL`,
		`ALTER TABLE approval.requests DROP CONSTRAINT requests_status_valid`,
		`ALTER TABLE approval.requests ADD CONSTRAINT requests_status_valid
			CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'SUPERSEDED'))`,
		`CREATE OR REPLACE FUNCTION approval.guard_request_change() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF TG_OP = 'DELETE' THEN
				RAISE EXCEPTION 'DELETE on approval.requests is not allowed: approval history is kept'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF OLD.status <> 'PENDING' THEN
				RAISE EXCEPTION 'approval request % is closed (%)', OLD.id, OLD.status
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF NEW.id IS DISTINCT FROM OLD.id
			   OR NEW.policy_version_id IS DISTINCT FROM OLD.policy_version_id
			   OR NEW.policy_version_number IS DISTINCT FROM OLD.policy_version_number
			   OR NEW.policy_checksum IS DISTINCT FROM OLD.policy_checksum
			   OR NEW.product_code IS DISTINCT FROM OLD.product_code
			   OR NEW.policy_scope IS DISTINCT FROM OLD.policy_scope
			   OR NEW.workflow_version_id IS DISTINCT FROM OLD.workflow_version_id
			   OR NEW.created_by IS DISTINCT FROM OLD.created_by
			   OR NEW.submitted_by IS DISTINCT FROM OLD.submitted_by
			   OR NEW.submitted_at IS DISTINCT FROM OLD.submitted_at THEN
				RAISE EXCEPTION 'approval request identity is immutable'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF NEW.status = 'PENDING' AND NEW.current_step < OLD.current_step THEN
				RAISE EXCEPTION 'the active step of an approval request only moves forward'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			RETURN NEW;
		END
		$$`,
		`CREATE OR REPLACE FUNCTION approval.guard_action_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		DECLARE
			r approval.requests%ROWTYPE;
		BEGIN
			SELECT * INTO r FROM approval.requests WHERE id = NEW.request_id;
			IF r.submitted_by = NEW.actor_id OR r.created_by = NEW.actor_id THEN
				RAISE EXCEPTION 'the draft creator or submitter cannot act on their own approval request'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF r.status <> 'PENDING' OR r.current_step IS DISTINCT FROM NEW.step_order THEN
				RAISE EXCEPTION 'only the active step of an open approval request accepts actions'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			RETURN NEW;
		END
		$$`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (r *M20261216000001HardenApprovalLifecycle) Down() error {
	for _, stmt := range []string{
		`CREATE OR REPLACE FUNCTION approval.guard_action_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		DECLARE
			r approval.requests%ROWTYPE;
		BEGIN
			SELECT * INTO r FROM approval.requests WHERE id = NEW.request_id;
			IF r.submitted_by = NEW.actor_id THEN
				RAISE EXCEPTION 'the submitter cannot act on their own approval request'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF r.status <> 'PENDING' OR r.current_step IS DISTINCT FROM NEW.step_order THEN
				RAISE EXCEPTION 'only the active step of an open approval request accepts actions'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			RETURN NEW;
		END
		$$`,
		`CREATE OR REPLACE FUNCTION approval.guard_request_change() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF TG_OP = 'DELETE' THEN
				RAISE EXCEPTION 'DELETE on approval.requests is not allowed: approval history is kept'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF OLD.status <> 'PENDING' THEN
				RAISE EXCEPTION 'approval request % is closed (%)', OLD.id, OLD.status
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF NEW.id IS DISTINCT FROM OLD.id
			   OR NEW.policy_version_id IS DISTINCT FROM OLD.policy_version_id
			   OR NEW.policy_version_number IS DISTINCT FROM OLD.policy_version_number
			   OR NEW.policy_checksum IS DISTINCT FROM OLD.policy_checksum
			   OR NEW.product_code IS DISTINCT FROM OLD.product_code
			   OR NEW.policy_scope IS DISTINCT FROM OLD.policy_scope
			   OR NEW.workflow_version_id IS DISTINCT FROM OLD.workflow_version_id
			   OR NEW.submitted_by IS DISTINCT FROM OLD.submitted_by
			   OR NEW.submitted_at IS DISTINCT FROM OLD.submitted_at THEN
				RAISE EXCEPTION 'approval request identity is immutable'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			IF NEW.status = 'PENDING' AND NEW.current_step < OLD.current_step THEN
				RAISE EXCEPTION 'the active step of an approval request only moves forward'
					USING ERRCODE = 'integrity_constraint_violation';
			END IF;
			RETURN NEW;
		END
		$$`,
		`DROP TRIGGER IF EXISTS requests_guard_change ON approval.requests`,
		`UPDATE approval.requests SET status = 'REJECTED' WHERE status = 'SUPERSEDED'`,
		`CREATE TRIGGER requests_guard_change BEFORE UPDATE OR DELETE ON approval.requests
			FOR EACH ROW EXECUTE FUNCTION approval.guard_request_change()`,
		`ALTER TABLE approval.requests DROP CONSTRAINT requests_status_valid`,
		`ALTER TABLE approval.requests ADD CONSTRAINT requests_status_valid
			CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED'))`,
		`ALTER TABLE approval.requests DROP COLUMN IF EXISTS created_by`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
