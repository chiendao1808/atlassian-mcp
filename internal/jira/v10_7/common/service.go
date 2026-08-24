package common

import "github.com/chiendao1808/atlassian-mcp/internal/jira/client"

const defaultAttachmentMaxBytes int64 = 104857600

// Service owns the shared Jira 10.7 authenticated client and static limits used
// by functional domain packages.
type Service struct {
	client             *client.AuthenticatedClient
	attachmentMaxBytes int64
}

// NewService returns shared Jira 10.7 state bound to a Bearer-authenticated client.
func NewService(client *client.AuthenticatedClient, attachmentMaxBytes ...int64) *Service {
	maxBytes := defaultAttachmentMaxBytes
	if len(attachmentMaxBytes) > 0 && attachmentMaxBytes[0] > 0 {
		maxBytes = attachmentMaxBytes[0]
	}
	return &Service{client: client, attachmentMaxBytes: maxBytes}
}

// Client exposes the configured authenticated Jira client to domain packages.
func (s *Service) Client() *client.AuthenticatedClient {
	return s.client
}

// AttachmentMaxBytes returns the decoded upload-size limit for attachment tools.
func (s *Service) AttachmentMaxBytes() int64 {
	return s.attachmentMaxBytes
}
