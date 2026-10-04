package server

import (
	"outlookgo/internal/config"
	"outlookgo/internal/imapmail"
	"strings"
)

// connectIMAP opens an authenticated IMAP connection for the account.
func (s *Server) connectIMAP(acct *config.Account) (*imapmail.Client, error) {
	secret, err := imapmail.SecretFor(*acct)
	if err != nil {
		return nil, err
	}
	return imapmail.Connect(*acct, secret)
}

func imapFolder(folder string) string {
	if folder == "" || strings.EqualFold(folder, "inbox") {
		return "INBOX"
	}
	return folder
}
