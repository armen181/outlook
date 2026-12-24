package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/server"
)

func cmdLogout(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: outlookgo logout <email>")
	}
	cfg, err := resolver()
	if err != nil {
		return err
	}
	acct, err := cfg.Find(args[0])
	if err != nil {
		return err
	}
	if err := auth.DeleteToken(acct.Key()); err != nil {
		return err
	}
	server.PurgeAccountCache(cfg, acct.Key())
	if cfg.Remove(acct.Email) {
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	fmt.Printf("Removed %s.\n", acct.Email)
	return nil
}
func cmdAccounts(args []string) error {
	cfg, err := resolver()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("accounts", flag.ExitOnError)
	jsonOut := fs.Bool("json", false, "JSON output")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(cfg)
	}
	if len(cfg.Accounts) == 0 {
		fmt.Println("No accounts configured. Run: outlookgo login <email>")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tEMAIL\tPROTOCOL\tAUTH\tDEFAULT")
	for _, a := range cfg.Accounts {
		def := ""
		if strings.EqualFold(a.Email, cfg.DefaultAccount) {
			def = "*"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", a.Name, a.Email, a.Protocol, a.AuthMethod, def)
	}
	return w.Flush()
}
func cmdDefault(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: outlookgo default <email>")
	}
	cfg, err := resolver()
	if err != nil {
		return err
	}
	acct, err := cfg.Find(args[0])
	if err != nil {
		return err
	}
	cfg.DefaultAccount = acct.Email
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("Default account set to %s.\n", acct.Email)
	return nil
}
func cmdMe(args []string) error {
	fs, account, jsonOut, _ := flagSet("me")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	cfg, err := resolver()
	if err != nil {
		return err
	}
	ref, rest := splitAccount(cfg, fs.Args(), 0)
	if ref == "" {
		ref = *account
	}
	if err := requireResolved(rest); err != nil {
		return err
	}
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	if acct.Protocol != config.ProtocolGraph {
		fmt.Printf("%s (%s account, protocol %s)\n", acct.Email, acct.AuthMethod, acct.Protocol)
		return nil
	}
	client := graph.NewClient(*acct)
	user, err := client.Me(context.Background())
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(user)
	}
	fmt.Printf("Name:  %s\nEmail: %s\nUPN:   %s\nID:    %s\n", user.DisplayName, user.Mail, user.UserPrincipalName, user.ID)
	return nil
}
