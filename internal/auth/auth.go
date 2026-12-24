// Package auth implements Microsoft Entra ID (Azure AD) OAuth 2.0 flows:
// device code, authorization code + PKCE, and refresh tokens.
package auth

import (
	"fmt"
	"strings"

	"outlookgo/internal/config"
)

// Well-known public clients that can be used for sign-in.
const (
	// DefaultClientID is "Microsoft Graph Command Line Tools". Some tenants
	// require admin approval for it.
	DefaultClientID = "14d82eec-204b-4c2f-b7e8-296a70dab67e"
	// ClientOutlook is the Outlook Mobile app (extracted from the Outlook APK).
	// Most organizations already approve it (their users sign in on phones),
	// which makes it the fallback when the default app needs admin consent.
	ClientOutlook = "27922004-5251-4030-b22d-91ecd9a37ea4"
	// ClientOffice is the Microsoft Office client ("d3590ed6-…").
	ClientOffice = "d3590ed6-52b3-4102-aeff-aad2292ab01c"
)

// ClientPresets maps friendly names to client IDs for CLI/UI use.
var ClientPresets = map[string]string{
	"graph":   DefaultClientID,
	"outlook": ClientOutlook,
	"office":  ClientOffice,
}

// ResolveClientID turns a preset name ("outlook", "office", "graph") or a raw
// client ID into a client ID. Empty means the default client.
func ResolveClientID(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return DefaultClientID
	}
	if id, ok := ClientPresets[strings.ToLower(v)]; ok {
		return id
	}
	return v
}

// GraphScopes are the delegated scopes needed for mail and calendar access via Microsoft Graph.
func GraphScopes() []string {
	return []string{
		"offline_access",
		"openid",
		"profile",
		"User.Read",
		"https://graph.microsoft.com/Calendars.ReadWrite",
		"https://graph.microsoft.com/Mail.ReadWrite",
		"https://graph.microsoft.com/Mail.Send",
	}
}

// AndroidAppRedirect is the redirect URI the Outlook Android app itself is
// registered with: msauth://<package>/<url-encoded base64 SHA-1 of the signing
// certificate>. Signing in with it (inside an embedded web view, like the
// Android app does) needs no loopback listener and no device code.
const AndroidAppRedirect = "msauth://com.microsoft.office.outlook/fcg80qvoM1YMKJZibjBwQcDfOno%3D"

// AppRedirectScheme is the custom scheme to intercept for the app sign-in flow.
const AppRedirectScheme = "msauth://"

// IsAppRedirect reports whether a URL is the app's OAuth redirect.
func IsAppRedirect(rawURL string) bool {
	return len(rawURL) >= len(AppRedirectScheme) && strings.EqualFold(rawURL[:len(AppRedirectScheme)], AppRedirectScheme)
}

// ResourceGraph and ResourceOutlook are the two API resources Microsoft
// clients can target. First-party apps are preauthorized per resource:
// the Outlook app identity may talk to the Outlook resource only.
const (
	ResourceGraph   = "graph"
	ResourceOutlook = "outlook"
)

// ResourceFor returns the API resource for an account: an explicit choice
// wins, otherwise it follows the sign-in app (Outlook/Office apps are
// preauthorized for the Outlook resource, not for Graph).
func ResourceFor(acct config.Account) string {
	if r := strings.ToLower(strings.TrimSpace(acct.Resource)); r == ResourceGraph || r == ResourceOutlook {
		return r
	}
	switch ResolveClientID(acct.ClientID) {
	case ClientOutlook, ClientOffice:
		return ResourceOutlook
	default:
		return ResourceGraph
	}
}

// OutlookScopes are the delegated scopes for the legacy Outlook resource
// (https://outlook.office365.com/), the only resource the Outlook Mobile app
// identity is preauthorized for.
func OutlookScopes() []string {
	return []string{
		"offline_access",
		"openid",
		"profile",
		"https://outlook.office365.com/Mail.ReadWrite",
		"https://outlook.office365.com/Mail.Send",
		"https://outlook.office365.com/Calendars.ReadWrite",
	}
}

// IMAPScopes are the delegated scopes needed for IMAP/SMTP access via OAuth (Microsoft 365 / Outlook.com).
func IMAPScopes() []string {
	return []string{
		"offline_access",
		"openid",
		"profile",
		"https://outlook.office.com/IMAP.AccessAsUser.All",
		"https://outlook.office.com/SMTP.Send",
	}
}

// ScopesFor returns the effective scopes for an account.
func ScopesFor(acct config.Account) []string {
	if len(acct.Scopes) > 0 {
		return acct.Scopes
	}
	if acct.Protocol == config.ProtocolIMAP {
		return IMAPScopes()
	}
	if ResourceFor(acct) == ResourceOutlook {
		return OutlookScopes()
	}
	return GraphScopes()
}

// ClientIDFor returns the effective OAuth client ID for an account.
func ClientIDFor(acct config.Account) string {
	return ResolveClientID(acct.ClientID)
}

// ConsentHelp explains how to unblock a tenant that requires admin approval
// and includes the admin-consent URL for the client.
func ConsentHelp(tenant, clientID string) string {
	if tenant == "" {
		tenant = "common"
	}
	if clientID == "" {
		clientID = DefaultClientID
	}
	return fmt.Sprintf(
		"your organization's admin has not approved this sign-in app.\n"+
			"  Options:\n"+
			"   1. retry with --client-id outlook   (the Outlook Mobile app; most companies already approve it)\n"+
			"   2. ask your admin to grant consent: https://login.microsoftonline.com/%s/adminconsent?client_id=%s",
		tenant, clientID)
}

// IsConsentError reports whether an OAuth error is an admin-consent problem.
func IsConsentError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"aadsts65001",
		"consent_required",
		"requires admin consent",
		"not consented",
		"approval required",
		"admin approval",
		"admin's approval",
		"requires your admin",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// IsRedirectMismatch reports whether Microsoft rejected the redirect URI
// (AADSTS50011): the app identity has no loopback redirect registered, so the
// device code flow must be used instead of a browser callback.
func IsRedirectMismatch(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "aadsts50011") ||
		(strings.Contains(msg, "redirect uri") && strings.Contains(msg, "does not match")) ||
		strings.Contains(msg, "redirect_uri_mismatch")
}

// SupportsLoopbackRedirect reports whether an app identity can complete a
// browser sign-in with a loopback redirect. Microsoft's own mobile/desktop app
// identities (Outlook, Office) do not register loopback redirects; the Graph
// CLI identity and custom registrations typically do.
func SupportsLoopbackRedirect(clientID string) bool {
	switch ResolveClientID(clientID) {
	case ClientOutlook, ClientOffice:
		return false
	default:
		return true
	}
}
