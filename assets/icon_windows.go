// Package assets embeds NoClip's native tray icons.
package assets

import _ "embed"

//go:embed NoClip.ico
var TrayIcon []byte
