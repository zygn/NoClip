package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Run against an isolated GTK Broadway display set up by the test runner.
func TestGTKLimitForm(t *testing.T) {
	if os.Getenv("NOCLIP_GTK_TEST") != "1" || os.Getenv("GDK_BACKEND") != "broadway" {
		t.Skip("requires a private Broadway test display")
	}
	original := gtkForm
	defer func() { gtkForm = original }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prev := limits{Count: 37, MiB: 1001}
	exercise := `
 function check(ok) { if (!ok) imports.system.exit(3); }
 GLib.timeout_add(GLib.PRIORITY_DEFAULT,250,()=>{
   check(files.read()===37 && size.read()===1001);
   files.scale.set_value(cfg.Counts.length-1);
   size.scale.set_value(cfg.Sizes.length-1);
   check(files.read()===1024 && size.read()===1048576);
   size.entry.set_text("0");
   check(!save.get_sensitive());
   reset.clicked();
   GLib.idle_add(GLib.PRIORITY_DEFAULT,()=>{
      check(files.read()===32 && size.read()===64 && save.get_sensitive());
      size.entry.set_text("2048");
      check(cfg.Sizes[size.scale.get_value()]===2048);
      files.entry.set_text("75");
      check(files.read()===75);
      save.clicked();
      return GLib.SOURCE_REMOVE;
   });
   return GLib.SOURCE_REMOVE;
 });
 `
	gtkForm = strings.Replace(original, "dialog.show_all();", exercise+"\ndialog.show_all();", 1)
	got, ok := editLimits(ctx, prev)
	if !ok || got.Count != 75 || got.MiB != 2048 {
		t.Fatal("form failed", got, ok)
	}
	gtkForm = strings.Replace(original, "dialog.show_all();", `GLib.idle_add(GLib.PRIORITY_DEFAULT,()=>{files.entry.set_text("8");dialog.response(Gtk.ResponseType.CANCEL);return GLib.SOURCE_REMOVE;});dialog.show_all();`, 1)
	if _, ok = editLimits(ctx, prev); ok || ctx.Err() != nil {
		t.Fatal("cancel failed")
	}
}
