package bootstrap

import (
	"github.com/goravel/framework/contracts/console"

	"github.com/lathief/RiskForge/app/console/commands"
)

func Commands() []console.Command {
	return []console.Command{
		commands.NewBootstrapAdminCommand(),
		commands.NewArchiveCommand(),
	}
}
