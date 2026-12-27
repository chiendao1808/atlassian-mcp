package jira

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/app"
	"github.com/chiendao1808/atlassian-mcp/internal/auth"
	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/tools"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7"
	"github.com/chiendao1808/atlassian-mcp/internal/transport"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Module wires Jira static configuration to exactly one Jira tool implementation.
type Module struct {
	getenv    func(string) string
	legacySvc *tools.Service
	v10Svc    *v10_7.Service
}

// NewModule returns a Jira module that reads process environment through getenv.
func NewModule(getenv func(string) string) *Module {
	return &Module{getenv: getenv}
}

// Name returns the registry key for Jira status and warnings.
func (m *Module) Name() string { return "jira" }

// ValidateStaticConfig enables one Jira implementation after static configuration is valid.
func (m *Module) ValidateStaticConfig(shared config.Shared) error {
	cfg, requested, err := LoadConfig(m.getenv, shared)
	if err != nil {
		return err
	}
	if !requested {
		return app.ErrModuleNotRequested
	}
	hc, err := transport.NewHTTPClient(shared, cfg.CAFile)
	if err != nil {
		return err
	}
	m.legacySvc = nil
	m.v10Svc = nil
	switch cfg.APIVersion {
	case APIVersionLegacy:
		m.legacySvc = tools.NewService(client.New(cfg.BaseURL.String(), hc, shared.MaxResponseBytes), auth.NewSessionStore(), m.getenv)
	case APIVersion10_7:
		m.v10Svc = v10_7.NewService(client.New(cfg.BaseURL.String(), hc, shared.MaxResponseBytes).WithAuthenticator(client.NewBearerAuthenticator(cfg.accessToken)), cfg.attachmentMaxBytes)
	}
	return nil
}

// RegisterTools registers the Jira tool roster for the selected API version.
func (m *Module) RegisterTools(server *mcp.Server) {
	if m.legacySvc != nil {
		m.legacySvc.Register(server)
		return
	}
	if m.v10Svc != nil {
		m.v10Svc.Register(server)
	}
}

// AutoAuthenticate starts Jira auth without blocking tool registration. Legacy Jira
// only attempts username/password session auth when both JIRA_USERNAME and
// JIRA_PASSWORD are configured; Jira 10.7 always revalidates the configured
// JIRA_ACCESS_TOKEN against /myself. Failures only warn on stderr: legacy tools remain
// unauthenticated, while Jira 10.7's stateless Bearer tools remain available.
func (m *Module) AutoAuthenticate(ctx context.Context, stderr io.Writer) {
	if m.v10Svc != nil {
		result := m.v10Svc.Authenticate(ctx, v10_7.AuthenticateInput{})
		if !result.Success {
			warning := "jira: automatic authentication using JIRA_ACCESS_TOKEN failed"
			// Only this fixed message is safe to add; other failure text stays out of the log.
			if result.Error != nil && result.Error.Message == transport.RedirectMessage {
				warning += ": " + transport.RedirectMessage
			}
			fmt.Fprintln(stderr, warning)
		}
		return
	}

	if m.legacySvc == nil {
		return
	}

	if strings.TrimSpace(m.getenv("JIRA_USERNAME")) == "" || m.getenv("JIRA_PASSWORD") == "" {
		return
	}
	result := m.legacySvc.Authenticate(ctx, tools.AuthenticateInput{})
	if !result.Success {
		message := "unknown error"
		if result.Error != nil {
			message = result.Error.Message
		}
		fmt.Fprintf(stderr, "jira: automatic authentication using JIRA_USERNAME/JIRA_PASSWORD failed: %s\n", message)
	}
}
