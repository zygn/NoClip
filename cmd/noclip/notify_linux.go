package main

import (
	"context"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
)

// Ask the notification server to use the installed NoClip desktop icon.
func desktopNotice(body string) {
	bus, err := dbus.SessionBus()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	obj := bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	hints := map[string]dbus.Variant{"transient": dbus.MakeVariant(true)}
	if os.Getenv("NOCLIP_SHELL") == "1" {
		hints["desktop-entry"] = dbus.MakeVariant("noclip")
	}
	obj.CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0, "NoClip", uint32(0), "noclip", "NoClip", body, []string{}, hints, int32(3000))
}
