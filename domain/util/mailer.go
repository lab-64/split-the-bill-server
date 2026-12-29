package util

import (
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

const smtpTimeout = 30 * time.Second

// SMTPMailer sends emails over SMTP. The configuration is read from the environment:
// SMTP_HOST, SMTP_PORT (587 for STARTTLS, 465 for TLS), SMTP_USER, SMTP_PASSWORD and SMTP_FROM.
type SMTPMailer struct {
	host     string
	port     string
	user     string
	password string
	from     string
}

func NewSMTPMailerFromEnv() *SMTPMailer {
	return &SMTPMailer{
		host:     os.Getenv("SMTP_HOST"),
		port:     os.Getenv("SMTP_PORT"),
		user:     os.Getenv("SMTP_USER"),
		password: os.Getenv("SMTP_PASSWORD"),
		from:     os.Getenv("SMTP_FROM"),
	}
}

func (m *SMTPMailer) IsConfigured() bool {
	return m.host != "" && m.port != "" && m.user != "" && m.password != "" && m.from != ""
}

// Send sends the email in the background, so the response time does not depend on the mail server. Errors are logged.
func (m *SMTPMailer) Send(to string, subject string, body string) {
	go func() {
		if err := m.send(to, subject, body); err != nil {
			log.Printf("Could not send email: %v", err)
		}
	}()
}

func (m *SMTPMailer) send(to string, subject string, body string) error {
	from, err := mail.ParseAddress(m.from)
	if err != nil {
		return fmt.Errorf("invalid SMTP_FROM: %w", err)
	}
	// reject line breaks to prevent header injection
	if strings.ContainsAny(to, "\r\n") {
		return ErrInvalidEmailAddress
	}
	recipient, err := mail.ParseAddress(to)
	if err != nil {
		return ErrInvalidEmailAddress
	}

	conn, err := m.dial()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(smtpTimeout)); err != nil {
		return err
	}

	client, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return err
	}
	defer client.Close()

	// port 465 is already encrypted, otherwise encryption via STARTTLS is required
	if m.port != "465" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP server does not support STARTTLS")
		}
		if err = client.StartTLS(&tls.Config{ServerName: m.host}); err != nil {
			return err
		}
	}
	if err = client.Auth(smtp.PlainAuth("", m.user, m.password, m.host)); err != nil {
		return err
	}
	if err = client.Mail(from.Address); err != nil {
		return err
	}
	if err = client.Rcpt(recipient.Address); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = writer.Write(buildMessage(from, recipient, subject, body)); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func (m *SMTPMailer) dial() (net.Conn, error) {
	address := net.JoinHostPort(m.host, m.port)
	dialer := &net.Dialer{Timeout: smtpTimeout}
	if m.port == "465" {
		return tls.DialWithDialer(dialer, "tcp", address, &tls.Config{ServerName: m.host})
	}
	return dialer.Dial("tcp", address)
}

func buildMessage(from *mail.Address, to *mail.Address, subject string, body string) []byte {
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	headers := []string{
		"From: " + from.String(),
		"To: " + to.String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + uuid.New().String() + "@" + domain + ">",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n")
}

var ErrInvalidEmailAddress = errors.New("invalid email address")
