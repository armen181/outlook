package imapmail

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"outlookgo/internal/config"
	"strings"
)

// Send delivers a message over SMTP using implicit TLS (465) or STARTTLS.
func Send(acct config.Account, secret Secret, msg Outgoing) error {
	host := acct.SMTPHost
	port := acct.SMTPPort
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	implicitTLS := port == 465 || acct.SMTPImplicitTLS
	if implicitTLS {
		conn, err = tls.Dial("tcp", addr, tlsConfig)
	} else {
		conn, err = net.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer client.Close()

	if !implicitTLS {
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

	if err := client.Mail(msg.From); err != nil {
		return err
	}
	all := append(append(append([]string{}, msg.To...), msg.Cc...), msg.Bcc...)
	for _, rcpt := range all {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	raw, err := BuildMIME(msg)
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
