package notify

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTP is one mail account: MSG91's under the business's name, or a shop's own.
type SMTP struct {
	Host      string
	Port      int
	User      string
	Password  string
	FromName  string
	FromEmail string
}

// MailMessage is one email with a plain and an HTML body.
type MailMessage struct {
	To      string
	ToName  string
	Subject string
	Text    string
	HTML    string
	ReplyTo string
}

// Send delivers the message: implicit TLS on 465, otherwise STARTTLS when the server offers it.
func (s SMTP) Send(m MailMessage) error {
	if s.Host == "" || s.FromEmail == "" {
		return errors.New("Email is not set up")
	}
	if _, err := mail.ParseAddress(m.To); err != nil {
		return permanentError{"Email address is not valid"}
	}
	port := s.Port
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 12 * time.Second}
	var conn net.Conn
	var err error
	if port == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: s.Host})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("Could not reach the mail server %s", addr)
	}
	_ = conn.SetDeadline(time.Now().Add(40 * time.Second))
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return errors.New("The mail server did not answer correctly")
	}
	defer client.Close()
	if port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: s.Host}); err != nil {
				return errors.New("Could not start a secure mail connection")
			}
		}
	}
	if s.User != "" {
		if ok, _ := client.Extension("AUTH"); ok {
			if err := client.Auth(smtp.PlainAuth("", s.User, s.Password, s.Host)); err != nil {
				return errors.New("The mail server refused the sign-in")
			}
		}
	}
	if err := client.Mail(s.FromEmail); err != nil {
		return permanentError{"The mail server refused the sender address"}
	}
	if err := client.Rcpt(m.To); err != nil {
		return permanentError{"The mail server refused the address " + m.To}
	}
	w, err := client.Data()
	if err != nil {
		return errors.New("The mail server did not accept the message")
	}
	if _, err := w.Write([]byte(s.build(m))); err != nil {
		return errors.New("The mail server did not accept the message")
	}
	if err := w.Close(); err != nil {
		return errors.New("The mail server did not accept the message")
	}
	return client.Quit()
}

func oneLine(v string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(v) }

func b64Lines(v string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(v))
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	return b.String()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s SMTP) build(m MailMessage) string {
	from := (&mail.Address{Name: oneLine(s.FromName), Address: s.FromEmail}).String()
	to := (&mail.Address{Name: oneLine(m.ToName), Address: oneLine(m.To)}).String()
	domain := s.FromEmail[strings.LastIndex(s.FromEmail, "@")+1:]
	boundary := "nb-" + randomHex(12)
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	if r := strings.TrimSpace(m.ReplyTo); r != "" {
		if a, err := mail.ParseAddress(r); err == nil {
			b.WriteString("Reply-To: " + a.String() + "\r\n")
		}
	}
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", oneLine(m.Subject)) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + randomHex(16) + "@" + domain + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64Lines(m.Text) + "\r\n")
	if m.HTML != "" {
		b.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64Lines(m.HTML) + "\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return b.String()
}
