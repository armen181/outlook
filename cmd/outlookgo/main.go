// Command outlookgo is a custom Go email client for Outlook.com / Microsoft 365
// (via Microsoft Graph) and generic IMAP/SMTP accounts.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is the application version (overridable with -ldflags).
var version = "0.1.0"

// stderrWriter is a seam for tests.
var stderrWriter io.Writer = os.Stderr

func main() {
	os.Exit(run(os.Args[1:]))
}

// run executes a command line, returning the process exit code.
func run(args []string) int {
	if len(args) < 1 {
		usage()
		return 2
	}
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "login":
		err = cmdLogin(rest)
	case "logout":
		err = cmdLogout(rest)
	case "accounts":
		err = cmdAccounts(rest)
	case "default":
		err = cmdDefault(rest)
	case "me":
		err = cmdMe(rest)
	case "folders":
		err = cmdFolders(rest)
	case "list":
		err = cmdList(rest)
	case "read":
		err = cmdRead(rest)
	case "send":
		err = cmdSend(rest)
	case "reply":
		err = cmdReply(rest)
	case "forward":
		err = cmdForward(rest)
	case "move":
		err = cmdMove(rest)
	case "delete":
		err = cmdDelete(rest)
	case "mark":
		err = cmdMark(rest)
	case "search":
		err = cmdSearch(rest)
	case "attachments":
		err = cmdAttachments(rest)
	case "mcp":
		err = cmdMCP(rest)
	case "serve":
		err = cmdServe(rest)
	case "calendars":
		err = cmdCalendars(rest)
	case "events":
		err = cmdEvents(rest)
	case "event-new":
		err = cmdEventNew(rest)
	case "event-update":
		err = cmdEventUpdate(rest)
	case "event-rm":
		err = cmdEventRm(rest)
	case "event-respond":
		err = cmdEventRespond(rest)
	case "help", "-h", "--help":
		usage()
		return 0
	case "version", "-v", "--version":
		fmt.Printf("outlookgo %s\n", version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func usage() {
	fmt.Print(`outlookgo — custom Go email client for Outlook/Microsoft 365 (Graph) and IMAP/SMTP

Usage:
  outlookgo <command> [account] [arguments] [flags]

Account:
  login <email>        Sign in / configure an account (flags below)
  logout <email>       Remove an account and its tokens
  accounts             List configured accounts
  default <email>      Set the default account
  me                   Show the signed-in profile

Mail:
  folders              List folders
  list                 List messages        [--folder inbox] [--top 25] [--unread] [--search q]
  read <id|uid>        Read a message       [--folder inbox] [--html]
  search <query>       Search messages      [--top 25] [--folder inbox]
  attachments <id|uid> List/save attachments [--save dir]

App (web UI):
  serve                Start the local Outlook-style app (mail + calendar)
  mcp                  Model Context Protocol server on stdio for AI agents
                       (read-only unless --allow-write; requires AI access in settings)

Calendar:
  calendars            List calendars
  events               List events          [--from date] [--to date] [--top 100]
  event-new            Create an event      --subject S --start "2026-02-01 14:00" [--end ...]
                                            [--all-day] [--location L] [--body B] [--attendees a@b,c@d]
  event-update <id>    Update an event      [--subject/--start/--end/--location/--body/--all-day/--attendees]
  event-rm <id>        Delete an event
  event-respond <id>   Respond to an invite --accept | --decline | --tentative [--comment C]

Compose:
  send                 Send a message       --to a@b[,c@d] [--cc] [--bcc] --subject S (--body B | --body-file f)
  reply <id|uid>       Reply                [--all] [--body B | --body-file f]
  forward <id|uid>     Forward              --to a@b [--body B]

Actions:
  move <id|uid> <folder>   Move message
  delete <id|uid>          Delete message   [--permanent]
  mark <id|uid>            Mark read        [--unread]

Flags:
  --account <ref>   Account name or email (default: default account)
  --json            Machine-readable JSON output
  --folder <name>   Folder ID/name (Graph well-known name or IMAP mailbox)

login flags:
  --protocol graph|imap     Sync protocol (default: graph)
  --auth oauth|password     Authentication method (default: oauth; password for IMAP)
  --flow device|pkce        OAuth flow (default: device; pkce opens a browser)
  --redirect-uri <uri>      PKCE redirect URI registered for your app (default: http://localhost:<port>/)
  --tenant <tenant>         Entra tenant: common|consumers|organizations|<id> (default: common)
  --client-id <id>          OAuth client ID (default: public Graph CLI client)
  --cloud <name>            public|us|cn|de sovereign cloud, or a custom https:// authority
  --imap-host/--imap-port   IMAP server (defaults from --provider)
  --imap-starttls           Use STARTTLS for IMAP instead of implicit TLS
  --smtp-host/--smtp-port   SMTP server
  --smtp-implicit-tls       Use implicit TLS for SMTP (default: implicit on 465, STARTTLS otherwise)
  --provider <name>         Preset: gmail, icloud, yahoo, outlook, qq, 163, 126
  --name <label>            Friendly account name

Examples:
  outlookgo login you@outlook.com
  outlookgo login you@gmail.com --protocol imap --provider gmail --auth oauth
  outlookgo login you@icloud.com --protocol imap --provider icloud --auth password
  outlookgo list --top 10
  outlookgo send --to someone@example.com --subject "Hi" --body "Hello"
  outlookgo read AAMkAD... --html > mail.html
`,
	)
}

// --- helpers ---

// --- commands ---

// --- calendar commands ---
