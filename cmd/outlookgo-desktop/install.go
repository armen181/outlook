package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// desktopEntry is the launcher definition written by --install.
const desktopEntry = `[Desktop Entry]
Type=Application
Version=1.0
Name=Outlook Go
GenericName=Mail and Calendar
Comment=Mail and calendar for Microsoft 365, Outlook.com and IMAP accounts
Exec=%s
Icon=outlookgo
Terminal=false
Categories=Network;Email;Office;
Keywords=email;mail;calendar;outlook;imap;
StartupNotify=true
StartupWMClass=outlookgo
`

// appSVG is the scalable icon installed for the launcher.
const appSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
  <rect x="8" y="8" width="240" height="240" rx="52" fill="#0F6CBD"/>
  <rect x="48" y="78" width="160" height="100" rx="6" fill="#ffffff"/>
  <path d="M48 82 L128 142 L208 82" fill="none" stroke="#0F6CBD" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/>
</svg>
`

type installPaths struct {
	dataDir string
	binPath string
	appsDir string
	iconSvg string
	iconPng string
	desktop string
}

func installTargets() (installPaths, error) {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return installPaths{}, err
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	bin, err := os.Executable()
	if err != nil {
		return installPaths{}, err
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}
	return installPaths{
		dataDir: dataHome,
		binPath: bin,
		appsDir: filepath.Join(dataHome, "applications"),
		iconSvg: filepath.Join(dataHome, "icons", "hicolor", "scalable", "apps", "outlookgo.svg"),
		iconPng: filepath.Join(dataHome, "icons", "hicolor", "256x256", "apps", "outlookgo.png"),
		desktop: filepath.Join(dataHome, "applications", "outlookgo.desktop"),
	}, nil
}

// installDesktopEntry writes the launcher entry and icons for the current user.
func installDesktopEntry() error {
	p, err := installTargets()
	if err != nil {
		return err
	}
	for _, dir := range []string{filepath.Dir(p.iconSvg), filepath.Dir(p.iconPng), p.appsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(p.iconSvg, []byte(appSVG), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(p.iconPng, iconPNG, 0o644); err != nil {
		return err
	}
	entry := fmt.Sprintf(desktopEntry, p.binPath)
	if err := os.WriteFile(p.desktop, []byte(entry), 0o755); err != nil {
		return err
	}
	fmt.Printf("Installed launcher entry: %s\n", p.desktop)
	fmt.Printf("Icon:                     %s\n", p.iconSvg)
	fmt.Printf("Executable:               %s\n", p.binPath)
	fmt.Println("\nOutlook Go should now appear in your application menu.")
	return nil
}
