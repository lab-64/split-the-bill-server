package mocks

// MailerMock records sent emails instead of sending them
type MailerMock struct {
	Configured bool
	SentTo     []string
	SentBodies []string
}

func (m *MailerMock) IsConfigured() bool {
	return m.Configured
}

func (m *MailerMock) Send(to string, subject string, body string) {
	m.SentTo = append(m.SentTo, to)
	m.SentBodies = append(m.SentBodies, body)
}
