// Package infrastructure holds the Goravel/PostgreSQL adapters for the policy module.
package infrastructure

import (
	"context"
	"time"

	"github.com/lathief/RiskForge/app/modules/policy/application"
	"github.com/lathief/RiskForge/app/modules/policy/domain"
	"github.com/lathief/RiskForge/app/platform/database"
)

const packageColumns = `p.id::text AS id, p.product_id::text AS product_id, pr.code AS product_code, p.scope, p.created_at`

const packageFrom = ` FROM policy.policy_packages p JOIN catalog.products pr ON pr.id = p.product_id`

const versionSummaryColumns = `v.id::text AS id, v.package_id::text AS package_id, pr.code AS product_code, p.scope,
	v.version_number, v.status, v.description, COALESCE(v.based_on_version_id::text, '') AS based_on_id,
	v.dictionary_schema_version, NULL::text AS snapshot, COALESCE(v.checksum, '') AS checksum,
	COALESCE(v.submitted_by::text, '') AS submitted_by, v.submitted_at,
	COALESCE(v.created_by::text, '') AS created_by, v.created_at, v.updated_at`

const versionColumns = `v.id::text AS id, v.package_id::text AS package_id, pr.code AS product_code, p.scope,
	v.version_number, v.status, v.description, COALESCE(v.based_on_version_id::text, '') AS based_on_id,
	v.dictionary_schema_version, v.snapshot::text AS snapshot, COALESCE(v.checksum, '') AS checksum,
	COALESCE(v.submitted_by::text, '') AS submitted_by, v.submitted_at,
	COALESCE(v.created_by::text, '') AS created_by, v.created_at, v.updated_at`

const versionFrom = ` FROM policy.policy_versions v
	JOIN policy.policy_packages p ON p.id = v.package_id
	JOIN catalog.products pr ON pr.id = p.product_id`

type packageRow struct {
	ID          string    `db:"id"`
	ProductID   string    `db:"product_id"`
	ProductCode string    `db:"product_code"`
	Scope       string    `db:"scope"`
	CreatedAt   time.Time `db:"created_at"`
}

func (r packageRow) toDomain() domain.Package {
	return domain.Package{ID: r.ID, ProductID: r.ProductID, ProductCode: r.ProductCode, Scope: r.Scope, CreatedAt: r.CreatedAt}
}

type versionRow struct {
	ID                      string     `db:"id"`
	PackageID               string     `db:"package_id"`
	ProductCode             string     `db:"product_code"`
	Scope                   string     `db:"scope"`
	VersionNumber           int        `db:"version_number"`
	Status                  string     `db:"status"`
	Description             string     `db:"description"`
	BasedOnID               string     `db:"based_on_id"`
	DictionarySchemaVersion int64      `db:"dictionary_schema_version"`
	Snapshot                *string    `db:"snapshot"`
	Checksum                string     `db:"checksum"`
	SubmittedBy             string     `db:"submitted_by"`
	SubmittedAt             *time.Time `db:"submitted_at"`
	CreatedBy               string     `db:"created_by"`
	CreatedAt               time.Time  `db:"created_at"`
	UpdatedAt               time.Time  `db:"updated_at"`
}

func (r versionRow) toDomain() domain.Version {
	v := domain.Version{
		ID: r.ID, PackageID: r.PackageID, ProductCode: r.ProductCode, Scope: r.Scope,
		Number: r.VersionNumber, Status: domain.Status(r.Status), Description: r.Description,
		BasedOnID: r.BasedOnID, DictionarySchemaVersion: r.DictionarySchemaVersion,
		Checksum: r.Checksum, SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.Snapshot != nil {
		v.Snapshot = []byte(*r.Snapshot)
	}
	return v
}

// PolicyRepository stores packages and versions in the policy schema.
type PolicyRepository struct {
	db *database.Manager
}

var _ application.PolicyRepository = (*PolicyRepository)(nil)

func NewPolicyRepository(db *database.Manager) *PolicyRepository {
	return &PolicyRepository{db: db}
}

// nullableText turns "" into SQL NULL for UUID columns that are optional.
func nullableText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// InsertPackage relies on the unique (product, scope) constraint. ON CONFLICT DO NOTHING turns
// a duplicate, including one from a concurrent request, into "no row returned".
func (r *PolicyRepository) InsertPackage(ctx context.Context, product application.ProductRef, scope, actorID string) (domain.Package, error) {
	var ids []string
	err := r.db.Querier(ctx).Select(&ids,
		`INSERT INTO policy.policy_packages (product_id, scope, created_by)
		 VALUES ($1::uuid, $2, NULLIF($3::text, '')::uuid)
		 ON CONFLICT (product_id, scope) DO NOTHING
		 RETURNING id::text`,
		product.ID, scope, actorID)
	if err != nil {
		return domain.Package{}, err
	}
	if len(ids) == 0 {
		return domain.Package{}, application.ErrPolicyExists
	}
	return r.FindPackage(ctx, ids[0], false)
}

func (r *PolicyRepository) FindPackage(ctx context.Context, id string, forUpdate bool) (domain.Package, error) {
	query := `SELECT ` + packageColumns + packageFrom + ` WHERE p.id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE OF p`
	}
	var rows []packageRow
	if err := r.db.Querier(ctx).Select(&rows, query, id); err != nil {
		return domain.Package{}, err
	}
	if len(rows) == 0 {
		return domain.Package{}, application.ErrPolicyNotFound
	}
	return rows[0].toDomain(), nil
}

type summaryRow struct {
	packageRow
	VersionCount              int        `db:"version_count"`
	LatestID                  *string    `db:"lv_id"`
	LatestVersionNumber       *int       `db:"lv_version_number"`
	LatestStatus              *string    `db:"lv_status"`
	LatestDescription         *string    `db:"lv_description"`
	LatestBasedOnID           *string    `db:"lv_based_on_id"`
	LatestDictionarySchemaVer *int64     `db:"lv_dictionary_schema_version"`
	LatestChecksum            *string    `db:"lv_checksum"`
	LatestSubmittedBy         *string    `db:"lv_submitted_by"`
	LatestSubmittedAt         *time.Time `db:"lv_submitted_at"`
	LatestCreatedBy           *string    `db:"lv_created_by"`
	LatestCreatedAt           *time.Time `db:"lv_created_at"`
	LatestUpdatedAt           *time.Time `db:"lv_updated_at"`
}

func (r *PolicyRepository) ListPackages(ctx context.Context, f application.ListFilter) ([]application.PackageSummary, int64, error) {
	// $1 is NULL when no product filter is given, so one parameterized query covers both cases.
	var product any
	if f.ProductCode != "" {
		product = f.ProductCode
	}
	q := r.db.Querier(ctx)
	var total []int64
	if err := q.Select(&total,
		`SELECT COUNT(*)`+packageFrom+` WHERE ($1::text IS NULL OR pr.code = $1::text)`, product); err != nil {
		return nil, 0, err
	}
	// LATERAL joins fetch version count and latest version summary in one query without reading snapshot JSONB.
	var rows []summaryRow
	if err := q.Select(&rows,
		`SELECT `+packageColumns+`,
		        COALESCE(vc.version_count, 0)::int AS version_count,
		        lv.id::text AS lv_id, lv.version_number AS lv_version_number, lv.status AS lv_status,
		        lv.description AS lv_description, COALESCE(lv.based_on_version_id::text, '') AS lv_based_on_id,
		        lv.dictionary_schema_version AS lv_dictionary_schema_version, COALESCE(lv.checksum, '') AS lv_checksum,
		        COALESCE(lv.submitted_by::text, '') AS lv_submitted_by, lv.submitted_at AS lv_submitted_at,
		        COALESCE(lv.created_by::text, '') AS lv_created_by, lv.created_at AS lv_created_at,
		        lv.updated_at AS lv_updated_at`+packageFrom+`
		   LEFT JOIN LATERAL (
		        SELECT COUNT(*) AS version_count FROM policy.policy_versions c WHERE c.package_id = p.id
		   ) vc ON TRUE
		   LEFT JOIN LATERAL (
		        SELECT v.id, v.version_number, v.status, v.description, v.based_on_version_id,
		               v.dictionary_schema_version, v.checksum, v.submitted_by, v.submitted_at,
		               v.created_by, v.created_at, v.updated_at
		          FROM policy.policy_versions v
		         WHERE v.package_id = p.id
		         ORDER BY v.version_number DESC
		         LIMIT 1
		   ) lv ON TRUE
		  WHERE ($1::text IS NULL OR pr.code = $1::text)
		  ORDER BY pr.code, p.scope
		  LIMIT $2 OFFSET $3`,
		product, f.PerPage, (f.Page-1)*f.PerPage); err != nil {
		return nil, 0, err
	}
	items := make([]application.PackageSummary, 0, len(rows))
	for _, row := range rows {
		item := application.PackageSummary{Package: row.toDomain(), VersionCount: row.VersionCount}
		if row.LatestID != nil {
			item.LatestVersion = domain.Version{
				ID: *row.LatestID, PackageID: row.ID, ProductCode: row.ProductCode, Scope: row.Scope,
				Number: *row.LatestVersionNumber, Status: domain.Status(*row.LatestStatus),
				Description: *row.LatestDescription, BasedOnID: *row.LatestBasedOnID,
				DictionarySchemaVersion: *row.LatestDictionarySchemaVer, Checksum: *row.LatestChecksum,
				SubmittedBy: *row.LatestSubmittedBy, SubmittedAt: row.LatestSubmittedAt,
				CreatedBy: *row.LatestCreatedBy, CreatedAt: *row.LatestCreatedAt, UpdatedAt: *row.LatestUpdatedAt,
			}
		}
		items = append(items, item)
	}
	return items, total[0], nil
}

// InsertDraft numbers the new version inside the statement. The caller holds the package
// row lock, so two concurrent inserts cannot read the same maximum.
func (r *PolicyRepository) InsertDraft(ctx context.Context, packageID, description, basedOnID string, dictionarySchemaVersion int64, actorID string) (domain.Version, error) {
	var ids []string
	err := r.db.Querier(ctx).Select(&ids,
		`INSERT INTO policy.policy_versions
		        (package_id, version_number, description, based_on_version_id, dictionary_schema_version, created_by)
		 SELECT $1::uuid, COALESCE(MAX(version_number), 0) + 1, $2, $3::text::uuid, $4::bigint, NULLIF($5::text, '')::uuid
		   FROM policy.policy_versions WHERE package_id = $1::uuid
		 RETURNING id::text`,
		packageID, description, nullableText(basedOnID), dictionarySchemaVersion, actorID)
	if err != nil {
		return domain.Version{}, err
	}
	return r.FindVersion(ctx, ids[0], false)
}

func (r *PolicyRepository) FindVersion(ctx context.Context, id string, forUpdate bool) (domain.Version, error) {
	query := `SELECT ` + versionColumns + versionFrom + ` WHERE v.id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE OF v`
	}
	var rows []versionRow
	if err := r.db.Querier(ctx).Select(&rows, query, id); err != nil {
		return domain.Version{}, err
	}
	if len(rows) == 0 {
		return domain.Version{}, application.ErrVersionNotFound
	}
	return rows[0].toDomain(), nil
}

type activeRefRow struct {
	ProductCode   string  `db:"product_code"`
	ProductActive bool    `db:"product_active"`
	Scope         string  `db:"scope"`
	VersionID     *string `db:"version_id"`
	VersionNumber *int    `db:"version_number"`
	Status        *string `db:"status"`
	Checksum      string  `db:"checksum"`
}

// FindActiveReference checks product existence/status and follows the active binding of
// (productCode, scope) in a single LEFT JOIN query without reading the snapshot.
func (r *PolicyRepository) FindActiveReference(ctx context.Context, productCode, scope string) (application.ActiveRef, error) {
	var rows []activeRefRow
	if err := r.db.Querier(ctx).Select(&rows,
		`SELECT pr.code AS product_code, (pr.status = 'ACTIVE') AS product_active,
		        COALESCE(p.scope, $2) AS scope, v.id::text AS version_id,
		        v.version_number, v.status, COALESCE(v.checksum, '') AS checksum
		   FROM catalog.products pr
		   LEFT JOIN policy.policy_packages p ON p.product_id = pr.id AND p.scope = $2
		   LEFT JOIN policy.active_policy_bindings b ON b.package_id = p.id
		   LEFT JOIN policy.policy_versions v ON v.id = b.policy_version_id
		  WHERE pr.code = $1`, productCode, scope); err != nil {
		return application.ActiveRef{}, err
	}
	if len(rows) == 0 {
		return application.ActiveRef{}, application.ErrProductNotFound
	}
	row := rows[0]
	if !row.ProductActive {
		return application.ActiveRef{}, application.ErrProductInactive
	}
	if row.VersionID == nil {
		return application.ActiveRef{}, application.ErrNoActivePolicy
	}
	return application.ActiveRef{
		VersionID: *row.VersionID, Number: *row.VersionNumber, Status: domain.Status(*row.Status),
		Checksum: row.Checksum, ProductCode: row.ProductCode, Scope: row.Scope,
	}, nil
}

func (r *PolicyRepository) ListVersions(ctx context.Context, packageID string) ([]domain.Version, error) {
	var rows []versionRow
	if err := r.db.Querier(ctx).Select(&rows,
		`SELECT `+versionSummaryColumns+versionFrom+` WHERE v.package_id = $1::uuid ORDER BY v.version_number DESC`,
		packageID); err != nil {
		return nil, err
	}
	out := make([]domain.Version, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *PolicyRepository) UpdateDraft(ctx context.Context, v domain.Version) (domain.Version, error) {
	var ids []string
	err := r.db.Querier(ctx).Select(&ids,
		`UPDATE policy.policy_versions
		    SET description = $2, dictionary_schema_version = $3::bigint, updated_at = now()
		  WHERE id = $1::uuid AND status = 'DRAFT'
		 RETURNING id::text`,
		v.ID, v.Description, v.DictionarySchemaVersion)
	if err != nil {
		return domain.Version{}, err
	}
	if len(ids) == 0 {
		return domain.Version{}, application.ErrVersionFrozen
	}
	return r.FindVersion(ctx, v.ID, false)
}

// FindBinding follows the active binding of a package. forUpdate locks the binding row (and,
// through FOR UPDATE OF b, only that row).
func (r *PolicyRepository) FindBinding(ctx context.Context, packageID string, forUpdate bool) (domain.Version, bool, error) {
	query := `SELECT b.policy_version_id::text FROM policy.active_policy_bindings b WHERE b.package_id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE OF b`
	}
	var ids []string
	if err := r.db.Querier(ctx).Select(&ids, query, packageID); err != nil {
		return domain.Version{}, false, err
	}
	if len(ids) == 0 {
		return domain.Version{}, false, nil
	}
	v, err := r.FindVersion(ctx, ids[0], false)
	if err != nil {
		return domain.Version{}, false, err
	}
	return v, true, nil
}

// BindActive inserts or moves the binding; the trigger checks the version is ACTIVE and of
// this package.
func (r *PolicyRepository) BindActive(ctx context.Context, packageID, versionID, actorID string) error {
	return r.db.Querier(ctx).Statement(
		`INSERT INTO policy.active_policy_bindings (package_id, policy_version_id, activated_by)
		 VALUES ($1::uuid, $2::uuid, NULLIF($3::text, '')::uuid)
		 ON CONFLICT (package_id) DO UPDATE
		    SET policy_version_id = EXCLUDED.policy_version_id, activated_by = EXCLUDED.activated_by, activated_at = now()`,
		packageID, versionID, actorID)
}

// SetStatus moves a version along the lifecycle; the trigger refuses any move SYSTEM_DESIGN.md
// 9.2 does not allow.
func (r *PolicyRepository) SetStatus(ctx context.Context, id string, from, to domain.Status) error {
	var ids []string
	if err := r.db.Querier(ctx).Select(&ids,
		`UPDATE policy.policy_versions SET status = $3, updated_at = now()
		  WHERE id = $1::uuid AND status = $2
		 RETURNING id::text`, id, string(from), string(to)); err != nil {
		return err
	}
	if len(ids) == 0 {
		return application.ErrVersionNotPending
	}
	return nil
}

func (r *PolicyRepository) Freeze(ctx context.Context, id string, snapshot []byte, checksum, actorID string) (domain.Version, error) {
	var ids []string
	err := r.db.Querier(ctx).Select(&ids,
		`UPDATE policy.policy_versions
		    SET status = 'PENDING_APPROVAL', snapshot = $2::text::jsonb, checksum = $3,
		        submitted_by = NULLIF($4::text, '')::uuid, submitted_at = now(), updated_at = now()
		  WHERE id = $1::uuid AND status = 'DRAFT'
		 RETURNING id::text`,
		id, string(snapshot), checksum, actorID)
	if err != nil {
		return domain.Version{}, err
	}
	if len(ids) == 0 {
		return domain.Version{}, application.ErrVersionFrozen
	}
	return r.FindVersion(ctx, id, false)
}
