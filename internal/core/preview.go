package core

import "strings"

// Preview is how the presence looks on Discord's card, for the settings window. It is built from the activity that
// was actually sent, so it shows what other people see.
type Preview struct {
	Watching   bool   `json:"watching"`  // "Watching <name>" (otherwise "Playing <name>")
	Listening  bool   `json:"listening"` // "Listening to <name>" (music)
	Name       string `json:"name"`
	Details    string `json:"details"`
	State      string `json:"state"`
	LargeImage string `json:"largeImage,omitempty"` // an http(s) address; empty when only an uploaded Discord asset is used
	LargeText  string `json:"largeText,omitempty"`
	SmallImage string `json:"smallImage,omitempty"` // the corner icon (the player's logo), when it is an http(s) address
	SmallText  string `json:"smallText,omitempty"`
	Start      int64  `json:"start,omitempty"` // epoch milliseconds
	End        int64  `json:"end,omitempty"`
	Button     string `json:"button,omitempty"`  // label of the link button
	Button2    string `json:"button2,omitempty"` // label of the second link button
	Linked     bool   `json:"linked,omitempty"`  // the details line and the cover open the catalog page
}

// PreviewOf describes an activity for the window. When an activity carries no name, Discord shows the application's:
// MPRP for the default application, else the configured application name (the best guess for one of the user's own).
func PreviewOf(a *Activity, cfg *Config) *Preview {
	if a == nil {
		return nil
	}
	p := &Preview{Watching: a.Type == activityWatching, Listening: a.Type == activityListening, Name: a.Name, Details: a.Details, State: a.State}
	if p.Name == "" && cfg != nil {
		p.Name = cfg.AppName
		if cfg.ClientID == DefaultClientID {
			p.Name = Name
		}
	}
	if a.Assets != nil {
		if strings.HasPrefix(a.Assets.LargeImage, "http://") || strings.HasPrefix(a.Assets.LargeImage, "https://") {
			p.LargeImage = a.Assets.LargeImage
		}
		if strings.HasPrefix(a.Assets.SmallImage, "http://") || strings.HasPrefix(a.Assets.SmallImage, "https://") {
			p.SmallImage = a.Assets.SmallImage
		}
		p.LargeText, p.SmallText = a.Assets.LargeText, a.Assets.SmallText
	}
	if a.Timestamps != nil {
		p.Start, p.End = a.Timestamps.Start, a.Timestamps.End
	}
	if len(a.Buttons) > 0 {
		p.Button = a.Buttons[0].Label
		if len(a.Buttons) > 1 {
			p.Button2 = a.Buttons[1].Label
		}
	}
	p.Linked = HasLinks(a)
	return p
}
