package bootstrap

import (
	"github.com/goravel/framework/contracts/database/schema"

	"github.com/lathief/RiskForge/database/migrations"
)

func Migrations() []schema.Migration {
	return []schema.Migration{
		&migrations.M20210101000001CreateJobsTable{},
		&migrations.M20261117000001CreateLogicalSchemas{},
		&migrations.M20261118000001CreateIdentityTables{},
		&migrations.M20261119000001CreateCatalogProductsTable{},
		&migrations.M20261120000001CreateDictionaryTables{},
		&migrations.M20261121000001CreatePolicyTables{},
		&migrations.M20261122000001CreatePolicyRacRulesTable{},
		&migrations.M20261123000001CreatePolicyScorecardTables{},
		&migrations.M20261124000001CreatePolicyDecisionMatrixTable{},
		&migrations.M20261125000001CreatePolicyTestCasesTable{},
		&migrations.M20261126000001CreatePolicyActiveBindingsTable{},
		&migrations.M20261127000001CreateDecisionTables{},
		&migrations.M20261128000001CreateApprovalWorkflowTables{},
		&migrations.M20261129000001CreateIdentityApprovalScopesTable{},
		&migrations.M20261129000002CreateApprovalRequestTables{},
		&migrations.M20261130000001CreateAuditEventsTable{},
		&migrations.M20261201000001CreatePolicyOneActiveVersionIndex{},
		&migrations.M20261202000001AddAuditEventsSequence{},
		&migrations.M20261211000001AddPerformanceIndexesAndPartitionHelpers{},
		&migrations.M20261211000002AddMetricsScraperRole{},
		&migrations.M20261212000001AddIdentityLifecycleAndSessions{},
		&migrations.M20261212000002CreateAPIClientsTables{},
		&migrations.M20261216000001HardenApprovalLifecycle{},
		&migrations.M20261216000002GrantLeastPrivilegeAppRole{},
	}
}
