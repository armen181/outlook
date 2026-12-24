package config

import "encoding/json"

// NotificationSettings controls desktop notifications from the desktop app.
type NotificationSettings struct {
	Desktop         bool   `json:"desktop"`
	Mail            bool   `json:"mail"`
	Calendar        bool   `json:"calendar"`
	CalendarMinutes int    `json:"calendarMinutes"`
	Sound           bool   `json:"sound"`
	SoundFile       string `json:"soundFile,omitempty"`
	Preview         bool   `json:"preview"`
	PollSeconds     int    `json:"pollSeconds"`
}

// AppearanceSettings controls the web UI look.
type AppearanceSettings struct {
	Theme     string `json:"theme"`     // auto | light | dark
	ListWidth string `json:"listWidth"` // full | comfortable
	// WindowControls places the sheet window buttons: "auto" (OS convention),
	// "left" (macOS style) or "right" (Windows/Linux style).
	WindowControls string `json:"windowControls,omitempty"`
}

// MailSettings controls mail list behaviour and offline caching.
type MailSettings struct {
	RefreshSeconds int  `json:"refreshSeconds"`
	ConfirmDelete  bool `json:"confirmDelete"`
	// CacheMinutes is how long folder/message listings are served from the
	// local cache before refetching (0 disables caching).
	CacheMinutes int `json:"cacheMinutes"`
	// OfflineDays is how long opened messages stay cached for offline reading
	// (0 disables message caching).
	OfflineDays int `json:"offlineDays"`
	// LoadRemoteImages fetches pictures embedded in messages from the network
	// (off by default: remote content is a tracking/privacy vector).
	LoadRemoteImages bool `json:"loadRemoteImages,omitempty"`
	// MarkReadOnOpen marks a message as read when it is opened.
	MarkReadOnOpen bool `json:"markReadOnOpen"`
	// Signature is appended to new messages (HTML allowed, empty = none).
	Signature string `json:"signature,omitempty"`
}

// MCPSettings controls the Model Context Protocol endpoint that lets local AI
// agents read the mailbox (read-only unless AllowWrite is set).
type MCPSettings struct {
	Enabled    bool   `json:"enabled"`
	Token      string `json:"token,omitempty"`      // bearer token for /mcp
	AllowWrite bool   `json:"allowWrite,omitempty"` // expose send/reply/move tools
	MaxResults int    `json:"maxResults,omitempty"` // clamp for list tools
	Port       int    `json:"port,omitempty"`       // desktop app: loopback port of the endpoint
}

// DefaultMCPPort is the fixed loopback port the desktop app offers AI access
// on, so the address configured in an agent survives restarts.
const DefaultMCPPort = 8485

// CalendarSettings controls the calendar view.
type CalendarSettings struct {
	// DefaultView is the view the calendar opens in: "week" or "month".
	DefaultView string `json:"defaultView"`
	// WeekStart is the first day of the week: "auto" (by language), "monday",
	// "sunday" or "saturday".
	WeekStart string `json:"weekStart"`
}

// DesktopSettings controls the native desktop shell.
type DesktopSettings struct {
	TrayIcon       bool `json:"trayIcon"`
	CloseToTray    bool `json:"closeToTray"`
	StartMinimized bool `json:"startMinimized"`
	// FreeMemory unloads the page a few minutes after the window was hidden; it
	// is loaded again when the window is shown.
	FreeMemory bool `json:"freeMemory"`
	// HardwareAcceleration draws the window with the graphics card: smoother
	// scrolling on large screens for about 20 MB more memory.
	HardwareAcceleration bool `json:"hardwareAcceleration"`
}

// AuthSettings controls which sign-in app (client ID) is used by default.
// Empty means the built-in default; "outlook"/"office" select Microsoft's
// pre-approved app identities; anything else is used as a raw client ID.
type AuthSettings struct {
	ClientID string `json:"clientId,omitempty"`
	// Resource selects the API resource: "" (auto: derived from the client),
	// "graph" or "outlook".
	Resource string `json:"resource,omitempty"`
}

// Settings is the complete application configuration surface.
type Settings struct {
	Notifications NotificationSettings `json:"notifications"`
	Appearance    AppearanceSettings   `json:"appearance"`
	Mail          MailSettings         `json:"mail"`
	Desktop       DesktopSettings      `json:"desktop"`
	Auth          AuthSettings         `json:"auth"`
	Calendar      CalendarSettings     `json:"calendar"`
	MCP           MCPSettings          `json:"mcp"`
}

// DefaultSettings returns the shipped defaults.
func DefaultSettings() Settings {
	return Settings{
		Notifications: NotificationSettings{
			Desktop:         true,
			Mail:            true,
			Calendar:        true,
			CalendarMinutes: 10,
			Sound:           true,
			Preview:         true,
			PollSeconds:     30,
		},
		Appearance: AppearanceSettings{Theme: "auto", ListWidth: "full", WindowControls: "auto"},
		Mail:       MailSettings{RefreshSeconds: 60, ConfirmDelete: true, CacheMinutes: 5, OfflineDays: 30, MarkReadOnOpen: true},
		// Closing the window hides the app to the tray by default (changeable in
		// Settings → Desktop; the tray menu can quit for real).
		Desktop:  DesktopSettings{TrayIcon: true, CloseToTray: true, StartMinimized: false, FreeMemory: true},
		Auth:     AuthSettings{ClientID: ""},
		Calendar: CalendarSettings{DefaultView: "week", WeekStart: "auto"},
		// AI agent access is off until the user turns it on.
		MCP: MCPSettings{Enabled: false, MaxResults: 50, Port: DefaultMCPPort},
	}
}

// EffectiveSettings returns the stored settings with defaults applied for
// fields that were never saved. Partial settings blocks merge over the
// defaults section by section (a stored "auth" block does not disable the
// tray icon, notifications, etc.).
func (c *Config) EffectiveSettings() Settings {
	s := DefaultSettings()
	if c.Settings == nil {
		return s
	}
	if c.settingsRaw != nil {
		applyRawSettings(&s, c.settingsRaw)
	} else {
		got := *c.Settings
		s.Notifications = got.Notifications
		s.Appearance = got.Appearance
		s.Mail = got.Mail
		s.Desktop = got.Desktop
		s.Auth = got.Auth
		s.Calendar = got.Calendar
		s.MCP = got.MCP
	}
	// Fill unset scalar fields.
	if s.Notifications.PollSeconds == 0 {
		s.Notifications.PollSeconds = 30
	}
	if s.Notifications.CalendarMinutes == 0 {
		s.Notifications.CalendarMinutes = 10
	}
	if s.Appearance.Theme == "" {
		s.Appearance.Theme = "auto"
	}
	if s.Appearance.ListWidth == "" {
		s.Appearance.ListWidth = "full"
	}
	if s.Mail.RefreshSeconds == 0 {
		s.Mail.RefreshSeconds = 60
	}
	if s.MCP.Port == 0 {
		s.MCP.Port = DefaultMCPPort
	}
	return s
}

// SetSettings validates and stores settings.
func (c *Config) SetSettings(s Settings) error {
	if err := validateSettings(&s); err != nil {
		return err
	}
	c.Settings = &s
	c.settingsRaw = nil // a complete, explicit settings object
	return nil
}

// applyRawSettings overlays only the sections present in the raw JSON.
func applyRawSettings(s *Settings, raw map[string]json.RawMessage) {
	s.ApplyJSON(raw)
}

// ApplyJSON overlays the sections present in raw onto s (partial update).
func (s *Settings) ApplyJSON(raw map[string]json.RawMessage) {
	for key, data := range raw {
		switch key {
		case "notifications":
			_ = json.Unmarshal(data, &s.Notifications)
		case "appearance":
			_ = json.Unmarshal(data, &s.Appearance)
		case "mail":
			_ = json.Unmarshal(data, &s.Mail)
		case "desktop":
			_ = json.Unmarshal(data, &s.Desktop)
		case "auth":
			_ = json.Unmarshal(data, &s.Auth)
		case "calendar":
			_ = json.Unmarshal(data, &s.Calendar)
		case "mcp":
			_ = json.Unmarshal(data, &s.MCP)
		}
	}
}
