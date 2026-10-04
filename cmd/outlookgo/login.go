package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strings"
	"time"
)

func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	protocol := fs.String("protocol", config.ProtocolGraph, "graph|imap")
	authMethod := fs.String("auth", config.AuthOAuth, "oauth|password")
	flow := fs.String("flow", "device", "device|pkce")
	tenant := fs.String("tenant", "common", "Entra tenant")
	clientID := fs.String("client-id", "", "OAuth client ID")
	cloud := fs.String("cloud", "public", "public|us|cn|de")
	imapHost := fs.String("imap-host", "", "IMAP host")
	imapPort := fs.Int("imap-port", 0, "IMAP port")
	smtpHost := fs.String("smtp-host", "", "SMTP host")
	smtpPort := fs.Int("smtp-port", 0, "SMTP port")
	provider := fs.String("provider", "", "provider preset: gmail, icloud, yahoo, outlook, qq, 163, 126")
	name := fs.String("name", "", "friendly account name")
	imapStartTLS := fs.Bool("imap-starttls", false, "use STARTTLS for IMAP (default: implicit TLS, or STARTTLS on port 143)")
	smtpImplicitTLS := fs.Bool("smtp-implicit-tls", false, "use implicit TLS for SMTP (default: implicit on 465, STARTTLS otherwise)")
	redirectURI := fs.String("redirect-uri", "", "PKCE redirect URI registered for your app (default: http://localhost:<port>/)")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: outlookgo login <email> [flags]")
	}
	email := strings.TrimSpace(fs.Arg(0))

	cfg, err := resolver()
	if err != nil {
		return err
	}

	acct := config.Account{
		Name:            *name,
		Email:           email,
		Protocol:        strings.ToLower(*protocol),
		AuthMethod:      strings.ToLower(*authMethod),
		Tenant:          *tenant,
		ClientID:        *clientID,
		Cloud:           *cloud,
		IMAPHost:        *imapHost,
		IMAPPort:        *imapPort,
		SMTPHost:        *smtpHost,
		SMTPPort:        *smtpPort,
		StartTLS:        *imapStartTLS,
		SMTPImplicitTLS: *smtpImplicitTLS,
	}
	if acct.Name == "" {
		acct.Name = email
	}
	if p := strings.ToLower(*provider); p != "" {
		preset, ok := imapmail.Providers[p]
		if !ok {
			return fmt.Errorf("unknown provider %q", p)
		}
		if acct.IMAPHost == "" {
			acct.IMAPHost = preset.IMAPHost
		}
		if acct.IMAPPort == 0 {
			acct.IMAPPort = preset.IMAPPort
		}
		if acct.SMTPHost == "" {
			acct.SMTPHost = preset.SMTPHost
		}
		if acct.SMTPPort == 0 {
			acct.SMTPPort = preset.SMTPPort
		}
	}
	if acct.AuthMethod == config.AuthOAuth && acct.Protocol == config.ProtocolIMAP {
		if acct.IMAPHost == "" {
			acct.IMAPHost = "outlook.office365.com"
		}
		if acct.IMAPPort == 0 {
			acct.IMAPPort = 993
		}
		if acct.SMTPHost == "" {
			acct.SMTPHost = "smtp.office365.com"
		}
		if acct.SMTPPort == 0 {
			acct.SMTPPort = 587
		}
	}

	ctx := context.Background()
	switch {
	case acct.AuthMethod == config.AuthPassword:
		if acct.Protocol != config.ProtocolIMAP {
			return fmt.Errorf("password auth is only supported with --protocol imap")
		}
		pw, err := promptPassword(fmt.Sprintf("Password for %s (app-specific password recommended): ", email))
		if err != nil {
			return err
		}
		tok := &auth.Token{Password: pw, ExpiresAt: time.Now()}
		if err := auth.SaveToken(acct.Key(), tok); err != nil {
			return err
		}
	case *flow == "app":
		redirect := auth.AndroidAppRedirect
		if env := os.Getenv("OUTLOOKGO_APP_REDIRECT"); env != "" {
			redirect = env
		}
		session, err := auth.NewPKCESession()
		if err != nil {
			return err
		}
		authURL := session.AuthorizeURL(acct, auth.ScopesFor(acct), redirect)
		fmt.Println("Open this URL and sign in (same as the Android app's own sign-in):")
		fmt.Println()
		fmt.Println("  " + authURL)
		fmt.Println()
		_ = auth.OpenBrowser(authURL)
		fmt.Println("When the page tries to open the app, copy the entire address-bar URL")
		fmt.Println("(it starts with msauth://) and paste it below.")
		fmt.Print("Redirect URL: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return fmt.Errorf("no redirect URL provided: %w", err)
		}
		code, state, err := auth.ParseAppRedirect(strings.TrimSpace(line))
		if err != nil {
			return err
		}
		if _, err := auth.ExchangePKCECode(ctx, acct, auth.ScopesFor(acct), session, code, redirect, state); err != nil {
			return consentAwareError(acct, err)
		}
	case *flow == "pkce" && auth.SupportsLoopbackRedirect(acct.ClientID):
		printConsentHint(acct)
		if _, err := auth.PKCELogin(ctx, acct, auth.ScopesFor(acct), *redirectURI, os.Stdout); err != nil {
			return consentAwareError(acct, err)
		}
	case *flow == "pkce":
		// Identities like the Outlook Mobile app register no loopback redirect:
		// the browser callback can never complete, so use the device code flow.
		fmt.Printf("The %s app has no loopback redirect registered — using the device code flow.\n", clientLabel(acct.ClientID))
		printConsentHint(acct)
		if _, err := auth.DeviceCodeLogin(ctx, acct, auth.ScopesFor(acct), os.Stdout); err != nil {
			return consentAwareError(acct, err)
		}
	default:
		printConsentHint(acct)
		if _, err := auth.DeviceCodeLogin(ctx, acct, auth.ScopesFor(acct), os.Stdout); err != nil {
			return consentAwareError(acct, err)
		}
	}

	cfg.AddOrUpdate(acct)
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("Account %s configured (%s over %s).\n", email, acct.AuthMethod, acct.Protocol)

	// Verify Graph access immediately so a broken setup is obvious (best effort).
	if acct.Protocol == config.ProtocolGraph && acct.AuthMethod == config.AuthOAuth {
		verifyCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if user, err := graph.NewClient(acct).Me(verifyCtx); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not verify Microsoft Graph access: %v\n", err)
		} else {
			switch {
			case user.DisplayName != "" && user.Mail != "":
				fmt.Printf("Signed in as %s <%s>.\n", user.DisplayName, user.Mail)
			case user.Mail != "":
				fmt.Printf("Signed in as %s.\n", user.Mail)
			case user.UserPrincipalName != "":
				fmt.Printf("Signed in as %s.\n", user.UserPrincipalName)
			}
		}
	}
	return nil
}

// printConsentHint warns CLI users about tenant admin-approval blocks when
// the default (non-Microsoft-app) client is in use.
// clientLabel names a sign-in app for humans.
func clientLabel(clientID string) string {
	switch auth.ResolveClientID(clientID) {
	case auth.ClientOutlook:
		return "Outlook Mobile"
	case auth.ClientOffice:
		return "Microsoft Office"
	case auth.DefaultClientID:
		return "Microsoft Graph CLI"
	default:
		return clientID
	}
}
func printConsentHint(acct config.Account) {
	if auth.ClientIDFor(acct) != auth.DefaultClientID {
		return
	}
	fmt.Fprintln(stderrWriter, `note: if the sign-in page says "Approval required", your organization has not approved`)
	fmt.Fprintln(stderrWriter, `      this app. Retry with: --client-id outlook   (the Outlook Mobile app, usually pre-approved)`)
	fmt.Fprintln(stderrWriter)
}

// consentAwareError adds actionable guidance for admin-consent failures.
func consentAwareError(acct config.Account, err error) error {
	if !auth.IsConsentError(err) {
		return err
	}
	return fmt.Errorf("%w\n\n%s", err, auth.ConsentHelp(acct.TenantOrDefault(), auth.ClientIDFor(acct)))
}
