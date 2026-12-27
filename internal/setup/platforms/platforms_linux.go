//go:build linux

// Package platforms selects the operations of one operating system at build time. The code itself
// belongs in the folder of that system.
package platforms

import "github.com/chiendao1808/atlassian-mcp/internal/setup/platforms/linux"

var (
	OpenConsole = linux.OpenConsole

	CreatePrivateDir  = linux.CreatePrivateDir
	CreatePrivateFile = linux.CreatePrivateFile
	InspectPrivate    = linux.InspectPrivate
	MovePrivate       = linux.MovePrivate

	UserEnv        = linux.UserEnv
	MachinePath    = linux.MachinePath
	UserPath       = linux.UserPath
	AppendUserPath = linux.AppendUserPath
	ReplaceFile    = linux.ReplaceFile
	Detach         = linux.Detach
)
