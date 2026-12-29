package service

type IMailer interface {
	// IsConfigured reports whether emails can be sent
	IsConfigured() bool

	// Send sends the email in the background
	Send(to string, subject string, body string)
}
