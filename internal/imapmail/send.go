package imapmail

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"outlookgo/internal/config"
	"strings"
	"time"
)

// smtpTimeout limits connecting and each server reply; sendTimeout the whole
// delivery including the upload of attachments.
var (
	smtpTimeout = 30 * time.Second
	sendTimeout = 10 * time.Minute
)

// envelope returns the bare sender and recipient addresses.
func envelope(msg Outgoing) (from string, rcpt []string, err error) {
	senders, err := parseAddressList([]string{msg.From})
	if err != nil {
		return "", nil, err
	}
	all, err := parseAddressList(append(append(append([]string{}, msg.To...), msg.Cc...), msg.Bcc...))
	if err != nil {
		return "", nil, err
	}
	for _, a := range all {
		rcpt = append(rcpt, a.Address)
	}
	return senders[0].Address, dedupeAddresses(rcpt), nil
}

// Send delivers a message over SMTP using implicit TLS (465) or STARTTLS.
func Send(acct config.Account, secret Secret, msg Outgoing) error {
	// Problems with the message surface before anything is transmitted.
	from, recipients, err := envelope(msg)
	if err != nil {
		return err
	}
	raw, err := BuildMIME(msg)
	if err != nil {
		return err
	}

	host := acct.SMTPHost
	port := acct.SMTPPort
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	dialer := &net.Dialer{Timeout: smtpTimeout}
	implicit := implicitTLS(&acct, port)
	if implicit {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}

	_ = conn.SetDeadline(time.Now().Add(smtpTimeout))
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer client.Close()

	if !implicit {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		} else if port == 587 {
			return fmt.Errorf("server does not support STARTTLS")
		}
	}

	var auth smtp.Auth
	if secret.AccessToken != "" {
		auth = &xoauth2SMTP{username: usernameFor(acct), token: secret.AccessToken}
	} else if secret.Password != "" {
		auth = smtp.PlainAuth("", usernameFor(acct), secret.Password, host)
	}
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	_ = conn.SetDeadline(time.Now().Add(sendTimeout))
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("recipient %s: %w", rcpt, err)
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(raw); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}

type xoauth2Client struct {
	Username string
	Token    string
}

func (a *xoauth2Client) Start() (string, []byte, error) {
	ir := []byte("user=" + a.Username + "\x01auth=Bearer " + a.Token + "\x01\x01")
	return "XOAUTH2", ir, nil
}

func (a *xoauth2Client) Next(challenge []byte) ([]byte, error) {
	return nil, fmt.Errorf("XOAUTH2: server rejected the token: %s", strings.TrimSpace(string(challenge)))
}

type xoauth2SMTP struct {
	username string
	token    string
}

func (a *xoauth2SMTP) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + a.username + "\x01auth=Bearer " + a.token + "\x01\x01"), nil
}

func (a *xoauth2SMTP) Next(fromServer []byte, more bool) ([]byte, error) {
	if more {
		return nil, fmt.Errorf("XOAUTH2: server rejected the token: %s", strings.TrimSpace(string(fromServer)))
	}
	return nil, nil
}

// implicitTLS tells whether the connection is encrypted from the first byte.
// Port 587 never is (RFC 6409); accounts were stored with the option set anyway.
func implicitTLS(acct *config.Account, port int) bool {
	return port == 465 || (acct.SMTPImplicitTLS && port != 587)
}
