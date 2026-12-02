package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrHeaderLine = errors.New("mail: header field contains CR or LF")

type Sender interface {
	Send(ctx context.Context, to, subject, text string) error
}

type Address struct {
	hostPort string
	host     string
	user     string
	password string
	from     string
}

func (a Address) Password() string { return a.password }

func ParseURL(rawURL string) (Address, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Address{}, fmt.Errorf("MAIL_URL: malformed URL")
	}
	if u.Scheme != "smtps" {
		return Address{}, fmt.Errorf("MAIL_URL: scheme must be smtps, got %q", u.Scheme)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		return Address{}, fmt.Errorf("MAIL_URL: missing host or port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return Address{}, fmt.Errorf("MAIL_URL: invalid port %q", portStr)
	}
	var user, password string
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	from := u.Query().Get("from")
	if from == "" {
		return Address{}, fmt.Errorf("MAIL_URL: from query parameter is required")
	}
	return Address{
		hostPort: u.Host,
		host:     host,
		user:     user,
		password: password,
		from:     from,
	}, nil
}

type adapter struct {
	addr Address
}

func New(addr Address) Sender {
	return &adapter{addr: addr}
}

func (a *adapter) Send(ctx context.Context, to, subject, text string) error {
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return ErrHeaderLine
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	d := &tls.Dialer{Config: &tls.Config{ServerName: a.addr.host}}
	conn, err := d.DialContext(ctx, "tcp", a.addr.hostPort)
	if err != nil {
		return err
	}
	defer conn.Close()
	dl, _ := ctx.Deadline()
	conn.SetDeadline(dl)
	c, err := smtp.NewClient(conn, a.addr.host)
	if err != nil {
		return fmt.Errorf("mail: smtp client: %w", err)
	}
	defer c.Quit()
	if err := c.Auth(smtp.PlainAuth("", a.addr.user, a.addr.password, a.addr.host)); err != nil {
		return fmt.Errorf("mail: auth: %w", err)
	}
	if err := c.Mail(a.addr.from); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}
	wc, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	msg := "From: " + a.addr.from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n" +
		"Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: " + messageID(a.addr.from) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		text
	if _, err := fmt.Fprint(wc, msg); err != nil {
		wc.Close()
		return fmt.Errorf("mail: write: %w", err)
	}
	return wc.Close()
}

func messageID(from string) string {
	b := make([]byte, 8)
	rand.Read(b)
	parts := strings.SplitN(from, "@", 2)
	domain := "localhost"
	if len(parts) == 2 {
		domain = parts[1]
	}
	return fmt.Sprintf("<%x.%d@%s>", b, time.Now().UnixNano(), domain)
}
