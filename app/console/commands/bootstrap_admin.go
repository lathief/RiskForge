// Package commands holds RiskForge operational Artisan CLI commands.
package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"github.com/lathief/RiskForge/app/facades"
	auditapp "github.com/lathief/RiskForge/app/modules/audit/application"
	auditinfra "github.com/lathief/RiskForge/app/modules/audit/infrastructure"
	identityapp "github.com/lathief/RiskForge/app/modules/identity/application"
	identitydomain "github.com/lathief/RiskForge/app/modules/identity/domain"
	identityinfra "github.com/lathief/RiskForge/app/modules/identity/infrastructure"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/app/platform/tx"
)

// ErrAdminAlreadyExists is returned when riskforge:bootstrap-admin is invoked on a database
// that already contains at least one active ADMIN user.
var ErrAdminAlreadyExists = errors.New("an active ADMIN user already exists; refusing to bootstrap another")

// BootstrapAdminRepository is the narrow persistence contract needed by BootstrapAdmin.
type BootstrapAdminRepository interface {
	LockAdmins(ctx context.Context) error
	CountActiveAdmins(ctx context.Context) (int, error)
	Insert(ctx context.Context, username, passwordHash string, active bool, roles []identitydomain.Role, scopes []identitydomain.ApprovalScope) (identitydomain.User, error)
}

// BootstrapAdmin creates the initial active ADMIN user exactly once under the admin advisory lock.
func BootstrapAdmin(
	ctx context.Context,
	repo BootstrapAdminRepository,
	hasher identityapp.PasswordHasher,
	txm tx.Manager,
	audit identityapp.AuditTrail,
	username, password string,
) (identitydomain.User, error) {
	username = strings.TrimSpace(username)
	var fields []identitydomain.FieldError
	switch {
	case username == "":
		fields = append(fields, identitydomain.FieldError{Field: "username", Issue: "required"})
	case !identitydomain.IsValidUsername(username):
		fields = append(fields, identitydomain.FieldError{Field: "username", Issue: "invalid_format"})
	case strings.HasPrefix(strings.ToLower(username), "svc_client_"):
		fields = append(fields, identitydomain.FieldError{Field: "username", Issue: "reserved_prefix"})
	}
	fields = append(fields, identitydomain.ValidatePassword(password)...)
	if len(fields) > 0 {
		return identitydomain.User{}, &identitydomain.ValidationError{Fields: fields}
	}

	hash, err := hasher.Make(password)
	if err != nil {
		return identitydomain.User{}, err
	}

	var created identitydomain.User
	err = txm.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := repo.LockAdmins(ctx); err != nil {
			return err
		}
		admins, err := repo.CountActiveAdmins(ctx)
		if err != nil {
			return err
		}
		if admins > 0 {
			return ErrAdminAlreadyExists
		}
		created, err = repo.Insert(ctx, username, hash, true, []identitydomain.Role{identitydomain.RoleAdmin}, nil)
		if err != nil {
			return err
		}
		if audit != nil {
			return audit.Record(ctx, identityapp.AuditEvent{
				Action:        "USER_CREATED",
				AggregateType: "USER",
				AggregateID:   created.ID,
				ActorID:       "",
				Data: map[string]any{
					"username":        created.Username,
					"active":          created.Active,
					"roles":           []string{string(identitydomain.RoleAdmin)},
					"approval_scopes": []string{},
					"bootstrap":       true,
				},
			})
		}
		return nil
	})
	return created, err
}

// BootstrapAdminCommand implements `./artisan riskforge:bootstrap-admin`.
type BootstrapAdminCommand struct{}

func NewBootstrapAdminCommand() *BootstrapAdminCommand { return &BootstrapAdminCommand{} }

func (c *BootstrapAdminCommand) Signature() string { return "riskforge:bootstrap-admin" }

func (c *BootstrapAdminCommand) Description() string {
	return "Idempotently create the initial production ADMIN user (refuses if any active ADMIN exists)"
}

func (c *BootstrapAdminCommand) Extend() command.Extend {
	return command.Extend{
		Category: "riskforge",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "username",
				Usage: "Username for the initial ADMIN account (default: BOOTSTRAP_ADMIN_USERNAME or 'admin')",
			},
			&command.StringFlag{
				Name:  "password",
				Usage: "Password for the initial ADMIN account (default: BOOTSTRAP_ADMIN_PASSWORD env var)",
			},
		},
	}
}

func (c *BootstrapAdminCommand) Handle(ctx console.Context) error {
	username := strings.TrimSpace(ctx.Option("username"))
	if username == "" {
		username = strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_USERNAME"))
	}
	if username == "" {
		username = "admin"
	}
	password := ctx.Option("password")
	if password == "" {
		password = os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	}

	db := database.NewManager(facades.DB())
	identityDB := db.WithModule("identity")
	auditDB := db.WithModule("audit")
	repo := identityinfra.NewUserRepository(identityDB)
	hasher := identityinfra.NewPasswordHasher(
		facades.Hash(),
		facades.Config().GetInt("hashing.limits.max_concurrent", 0),
		time.Duration(facades.Config().GetInt("hashing.limits.queue_timeout_ms", 1000))*time.Millisecond,
	)
	auditRecorder := auditapp.NewRecorder(auditinfra.NewEventRepository(auditDB))
	identityAudit := identityinfra.NewAuditLog(auditRecorder)

	user, err := BootstrapAdmin(ctx, repo, hasher, identityDB, identityAudit, username, password)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	ctx.Success(fmt.Sprintf("bootstrapped initial ADMIN user %q (id=%s)", user.Username, user.ID))
	return nil
}
