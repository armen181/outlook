package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
	"strings"

	"golang.org/x/term"
)

func resolver() (*config.Config, error) {
	return config.Load()
}

// splitAccount picks a leading positional account reference when present.
// wantArgs is the number of non-account positional arguments the command needs.
func splitAccount(cfg *config.Config, args []string, wantArgs int) (string, []string) {
	if len(args) > wantArgs {
		ref := args[0]
		if _, err := cfg.Find(ref); err == nil && !looksLikeID(ref) {
			return ref, args[1:]
		}
	}
	return "", args
}

// looksLikeID avoids consuming message ids that happen to match an account name.
func looksLikeID(s string) bool {
	if len(s) > 20 {
		return true
	}
	_, err := strconv.ParseUint(s, 10, 32)
	return err == nil && len(s) >= 4
}
func resolveAccount(cfg *config.Config, ref string) (*config.Account, error) {
	return cfg.Find(ref)
}

// requireResolved rejects leftover positional arguments for commands that take
// no message references, so an unknown account name is reported instead of
// silently falling back to the default account.
func requireResolved(rest []string) error {
	if len(rest) > 0 {
		return fmt.Errorf("account %q not found", rest[0])
	}
	return nil
}
func flagSet(name string) (*flag.FlagSet, *string, *bool, *string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	account := fs.String("account", "", "account name or email")
	jsonOut := fs.Bool("json", false, "JSON output")
	folder := fs.String("folder", "", "folder (Graph well-known name / IMAP mailbox)")
	return fs, account, jsonOut, folder
}

// parseInterspersed parses flags that appear before, between or after positional
// arguments (the stdlib flag package stops at the first positional argument).
func parseInterspersed(fs *flag.FlagSet, args []string) error {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return fs.Parse(append(flags, positional...))
}
func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
func truncate(s string, n int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\t", " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
func headerAddress(r *graph.Recipient) string {
	if r == nil {
		return ""
	}
	if r.EmailAddress.Name != "" {
		return fmt.Sprintf("%s <%s>", r.EmailAddress.Name, r.EmailAddress.Address)
	}
	return r.EmailAddress.Address
}
func parseList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
func readBody(body, bodyFile string) (string, error) {
	if bodyFile != "" {
		data, err := os.ReadFile(bodyFile)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	if body == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	return body, nil
}
func promptPassword(prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		sc := bufio.NewScanner(os.Stdin)
		if sc.Scan() {
			return sc.Text(), nil
		}
		return "", fmt.Errorf("no password provided on stdin")
	}
	fmt.Fprint(os.Stderr, prompt)
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(pw), nil
}

// imapSecret loads the credential for an IMAP account.
func imapSecret(acct *config.Account) (imapmail.Secret, error) {
	return imapmail.SecretFor(*acct)
}
