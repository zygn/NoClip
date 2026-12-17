// GTK 3 settings form for the Linux binary. ARGV contains only numeric settings.
imports.gi.versions.Gtk = '3.0';
const {Gtk, GLib} = imports.gi;
const cfg = JSON.parse(ARGV[0]);
GLib.set_application_name('NoClip');
Gtk.init(null);
Gtk.Window.set_default_icon_name('noclip');

const dialog = new Gtk.Dialog({
    title: 'NoClip 파일 수신 한도',
    resizable: false,
    modal: true,
    window_position: Gtk.WindowPosition.CENTER,
});
const content = new Gtk.Box({
    orientation: Gtk.Orientation.VERTICAL,
    margin_start: 20, margin_end: 20, margin_top: 16, margin_bottom: 12,
    spacing: 12,
});
dialog.get_content_area().add(content);
const label = text => new Gtk.Label({label: text, xalign: 0});
content.add(label('한 번에 주고받는 파일에 적용됩니다. 두 PC의 설정이 함께 바뀝니다.'));
const hint = label('');
hint.get_style_context().add_class('dim-label');

const reset = dialog.add_button('기본값 복원', 42);
dialog.get_action_area().set_child_secondary(reset, true);
dialog.add_button('취소', Gtk.ResponseType.CANCEL);
const save = dialog.add_button('저장', Gtk.ResponseType.OK);
save.get_style_context().add_class('suggested-action');
dialog.set_default_response(Gtk.ResponseType.OK);

function makeRow(title, unit, steps, current) {
    const box = new Gtk.Box({orientation: Gtk.Orientation.VERTICAL, spacing: 2});
    const group = new Gtk.Box({orientation: Gtk.Orientation.HORIZONTAL, spacing: 10});
    const scale = Gtk.Scale.new_with_range(Gtk.Orientation.HORIZONTAL, 0, steps.length - 1, 1);
    scale.set_draw_value(false);
    scale.set_round_digits(0);
    scale.set_increments(1, 8);
    scale.set_size_request(250, -1);
    const entry = new Gtk.Entry({
        text: String(current), width_chars: 9, max_width_chars: 9, xalign: 1,
        max_length: 10, input_purpose: Gtk.InputPurpose.DIGITS, activates_default: true,
    });
    const heading = label(title);
    heading.set_mnemonic_widget(entry);
    scale.get_accessible().set_name(title);
    entry.get_accessible().set_name(title + ' (' + unit + ')');
    const suffix = label(unit);
    suffix.set_size_request(32, -1);
    box.add(heading);
    box.add(group);
    group.pack_start(scale, true, true, 0);
    group.pack_start(entry, false, false, 0);
    group.pack_start(suffix, false, false, 0);
    content.add(box);

    let updating = false;
    const read = () => {
        const text = entry.get_text().trim();
        const value = Number(text);
        return /^[0-9]+$/.test(text) && value >= 1 && value <= steps[steps.length - 1] ? value : 0;
    };
    const moveThumb = () => {
        const value = read();
        if (!value) return;
        let i = 0;
        while (i + 1 < steps.length && steps[i] + steps[i + 1] < 2 * value) i++;
        updating = true;
        scale.set_value(i);
        updating = false;
    };
    moveThumb();
    entry.connect('changed', () => {
        if (!updating) moveThumb();
        validate();
    });
    scale.connect('value-changed', () => {
        if (updating) return;
        updating = true;
        entry.set_text(String(steps[Math.round(scale.get_value())]));
        updating = false;
    });
    return {entry, scale, read};
}
const files = makeRow('최대 파일 수', '개', cfg.Counts, cfg.Current.Count);
const size = makeRow('최대 총용량', 'MiB', cfg.Sizes, cfg.Current.MiB);
content.add(hint);

function validate() {
    const count = files.read();
    const mib = size.read();
    save.set_sensitive(Boolean(count && mib));
    if (!count) hint.set_text('파일 수는 1부터 1,024 사이의 정수로 입력하세요.');
    else if (!mib) hint.set_text('총용량은 1부터 1,048,576 MiB 사이의 정수로 입력하세요.');
    else if (mib >= 1024) hint.set_text('총용량은 약 ' + (mib / 1024).toFixed(2) + ' GiB입니다.');
    else hint.set_text('1 GiB는 1,024 MiB입니다.');
}
validate();
dialog.show_all();
for (;;) {
    const choice = dialog.run();
    if (choice === 42) {
        files.entry.set_text(String(cfg.Defaults.Count));
        size.entry.set_text(String(cfg.Defaults.MiB));
        continue;
    }
    if (choice === Gtk.ResponseType.OK && files.read() && size.read())
        print(files.read() + ' ' + size.read());
    break;
}
dialog.destroy();
