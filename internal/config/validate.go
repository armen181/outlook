package config

import (
	"fmt"
	"strings"
)

// validateSettings clamps numbers to their supported range, fills unset fields
// and rejects values that have no sensible replacement.
func validateSettings(s *Settings) error {
	if s.Notifications.PollSeconds == 0 {
		s.Notifications.PollSeconds = 30
	}
	if s.Notifications.PollSeconds < 10 {
		s.Notifications.PollSeconds = 10
	}
	if s.Notifications.PollSeconds > 3600 {
		s.Notifications.PollSeconds = 3600
	}
	if s.Notifications.CalendarMinutes == 0 {
		s.Notifications.CalendarMinutes = 10
	}
	if s.Notifications.CalendarMinutes < 1 {
		s.Notifications.CalendarMinutes = 1
	}
	if s.Notifications.CalendarMinutes > 240 {
		s.Notifications.CalendarMinutes = 240
	}
	switch strings.ToLower(s.Appearance.Theme) {
	case "":
		s.Appearance.Theme = "auto"
	case "auto", "light", "dark":
		s.Appearance.Theme = strings.ToLower(s.Appearance.Theme)
	default:
		return fmt.Errorf("theme must be auto, light or dark (got %q)", s.Appearance.Theme)
	}
	switch strings.ToLower(s.Appearance.ListWidth) {
	case "":
		s.Appearance.ListWidth = "full"
	case "full", "comfortable":
		s.Appearance.ListWidth = strings.ToLower(s.Appearance.ListWidth)
	default:
		return fmt.Errorf("listWidth must be full or comfortable (got %q)", s.Appearance.ListWidth)
	}
	if s.Mail.RefreshSeconds == 0 {
		s.Mail.RefreshSeconds = 60
	}
	if s.Mail.RefreshSeconds < 15 {
		s.Mail.RefreshSeconds = 15
	}
	if s.Mail.RefreshSeconds > 3600 {
		s.Mail.RefreshSeconds = 3600
	}
	if s.Mail.CacheMinutes < 0 {
		s.Mail.CacheMinutes = 0
	}
	if s.Mail.CacheMinutes > 1440 {
		s.Mail.CacheMinutes = 1440
	}
	if s.Mail.OfflineDays < 0 {
		s.Mail.OfflineDays = 0
	}
	if s.Mail.OfflineDays > 3650 {
		s.Mail.OfflineDays = 3650
	}
	switch strings.ToLower(strings.TrimSpace(s.Auth.ClientID)) {
	case "", "graph", "outlook", "office":
		s.Auth.ClientID = strings.ToLower(strings.TrimSpace(s.Auth.ClientID))
	default:
		s.Auth.ClientID = strings.TrimSpace(s.Auth.ClientID)
	}
	s.MCP.Token = strings.TrimSpace(s.MCP.Token)
	if s.MCP.MaxResults == 0 {
		s.MCP.MaxResults = 50
	}
	if s.MCP.MaxResults < 1 {
		s.MCP.MaxResults = 1
	}
	if s.MCP.MaxResults > 200 {
		s.MCP.MaxResults = 200
	}
	if s.MCP.Port == 0 {
		s.MCP.Port = DefaultMCPPort
	}
	if s.MCP.Port < 1024 || s.MCP.Port > 65535 {
		return fmt.Errorf("AI access port must be between 1024 and 65535 (got %d)", s.MCP.Port)
	}
	if s.MCP.Enabled && (len(s.MCP.Token) < 16 || len(s.MCP.Token) > 128) {
		return fmt.Errorf("MCP access token must be 16-128 characters (leave it empty to generate one)")
	}
	switch strings.ToLower(strings.TrimSpace(s.Appearance.WindowControls)) {
	case "", "auto":
		s.Appearance.WindowControls = "auto"
	case "left", "right":
		s.Appearance.WindowControls = strings.ToLower(strings.TrimSpace(s.Appearance.WindowControls))
	default:
		return fmt.Errorf("window buttons must be auto, left or right (got %q)", s.Appearance.WindowControls)
	}
	switch strings.ToLower(strings.TrimSpace(s.Calendar.DefaultView)) {
	case "", "week":
		s.Calendar.DefaultView = "week"
	case "month":
		s.Calendar.DefaultView = "month"
	default:
		return fmt.Errorf("calendar default view must be week or month (got %q)", s.Calendar.DefaultView)
	}
	switch strings.ToLower(strings.TrimSpace(s.Calendar.WeekStart)) {
	case "", "auto":
		s.Calendar.WeekStart = "auto"
	case "monday", "sunday", "saturday":
		s.Calendar.WeekStart = strings.ToLower(strings.TrimSpace(s.Calendar.WeekStart))
	default:
		return fmt.Errorf("week start must be auto, monday, sunday or saturday (got %q)", s.Calendar.WeekStart)
	}
	switch strings.ToLower(strings.TrimSpace(s.Auth.Resource)) {
	case "", "auto":
		s.Auth.Resource = ""
	case "graph", "outlook":
		s.Auth.Resource = strings.ToLower(strings.TrimSpace(s.Auth.Resource))
	default:
		return fmt.Errorf("sign-in resource must be graph or outlook (got %q)", s.Auth.Resource)
	}
	return nil
}
