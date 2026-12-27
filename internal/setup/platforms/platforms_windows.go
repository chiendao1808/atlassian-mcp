//go:build windows

// Package platforms selects the operations of one operating system at build time. The code itself
// belongs in the folder of that system.
package platforms

import "github.com/chiendao1808/atlassian-mcp/internal/setup/platforms/windows"

var (
	OpenConsole = windows.OpenConsole

	CreatePrivateDir  = windows.CreatePrivateDir
	CreatePrivateFile = windows.CreatePrivateFile
	InspectPrivate    = windows.InspectPrivate
	MovePrivate       = windows.MovePrivate

	UserEnv        = windows.UserEnv
	MachinePath    = windows.MachinePath
	UserPath       = windows.UserPath
	AppendUserPath = windows.AppendUserPath
	ReplaceFile    = windows.ReplaceFile
	Detach         = windows.Detach
)
