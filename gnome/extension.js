// SPDX-License-Identifier: GPL-2.0-or-later
import Clutter from 'gi://Clutter';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import St from 'gi://St';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import * as PopupMenu from 'resource:///org/gnome/shell/ui/popupMenu.js';

const CLIP = St.ClipboardType.CLIPBOARD;
const FILES = 'x-special/gnome-copied-files';
const URI = 'text/uri-list';

export default class NoClip extends Extension {
    enable() {
        // The session bus accepts only activation. Clipboard data stays on
        // the private pipes between Shell and the worker.
        this._activation = Gio.DBusExportedObject.wrapJSObject(
            '<node><interface name="org.gnome.Shell.Extensions.NoClip">' +
            '<method name="Activate"/></interface></node>', this);
        this._activation.export(Gio.DBus.session, '/org/gnome/Shell/Extensions/NoClip');
        if (!this._stopped)
            this._openService();
    }

    Activate() {
        this._stopped = false;
        if (!this._indicator)
            this._openService();
        else if (!this._process)
            this._start();
        this._indicator.menu.open();
    }

    _openService() {
        this._indicator = new PanelMenu.Button(0.0, 'NoClip');
        const icon = Gio.File.new_for_path(this.path + '/noclip.svg');
        this._icon = new St.Icon({gicon: new Gio.FileIcon({file: icon}), style_class: 'system-status-icon'});
        this._gray = new Clutter.DesaturateEffect({factor: 1.0});
        this._icon.add_effect(this._gray);
        this._indicator.add_child(this._icon);
        const menu = this._indicator.menu;
        const label = text => {
            const item = new PopupMenu.PopupMenuItem(text, {reactive: false, can_focus: false});
            menu.addMenuItem(item);
            return item.label;
        };
        label('NoClip 1.0');
        this._status = label('시작 중');
        this._local = label('내 IP');
        this._remote = label('상대 IP');
        this._code = label('확인 코드');
        this._code.get_parent().hide();
        menu.addMenuItem(new PopupMenu.PopupSeparatorMenuItem());
        menu.addAction('IP로 연결하기', () => this._send({Op: 'ip'}));
        this._sendFolder = menu.addAction('폴더 보내기', () => this._send({Op: 'sendFolder'}));
        this._sendFolder.setSensitive(false);
        menu.addAction('클립보드 공유 범위 설정', () => this._send({Op: 'folder'}));
        this._limits = menu.addAction('파일 수신 한도', () => this._send({Op: 'limits'}));
        this._mute = menu.addAction('수신 알림 끄기', () => this._send({Op: 'mute'}));
        menu.addMenuItem(new PopupMenu.PopupSeparatorMenuItem());
        this._pause = menu.addAction('공유 일시 중지', () => this._send({Op: 'pause'}));
        this._forget = menu.addAction('기기 등록 해제', () => this._send({Op: 'forget'}));
        menu.addMenuItem(new PopupMenu.PopupSeparatorMenuItem());
        menu.addAction('서비스 종료', () => {
            this._stopped = true;
            this._closeService();
        });
        Main.panel.addToStatusArea(this.uuid, this._indicator);
        this._clip = St.Clipboard.get_default();
        this._selection = global.display.get_selection();
        this._epoch = 0;
        this._seq = 0;
        this._signal = this._selection.connect('owner-changed', (_sel, type) => {
            if (this._epoch && type === Meta.SelectionType.SELECTION_CLIPBOARD)
                this._changed();
        });
        this._start();
    }

    _start() {
        if (this._process) return;
        this._status.text = '시작 중';
        try {
            const launcher = new Gio.SubprocessLauncher({
                flags: Gio.SubprocessFlags.STDIN_PIPE | Gio.SubprocessFlags.STDOUT_PIPE,
            });
            launcher.setenv('NOCLIP_SHELL', '1', true);
            const process = launcher.spawnv([this.path + '/noclip', '--gnome']);
            this._process = process;
            this._queue = [];
            this._writing = false;
            this._output = process.get_stdin_pipe();
            const input = new Gio.DataInputStream({base_stream: process.get_stdout_pipe()});
            this._read(process, input);
            process.wait_async(null, (p, res) => {
                try { p.wait_finish(res); } catch { /* exited */ }
                if (this._process === p) this._stop(false);
            });
        } catch {
            this._status.text = '실행 실패, 설치 경로 확인';
        }
    }

    _read(process, input) {
        input.read_line_async(GLib.PRIORITY_DEFAULT, null, (stream, result) => {
            if (this._process !== process) return;
            try {
                const [line] = stream.read_line_finish_utf8(result);
                if (line === null) return;
                const m = JSON.parse(line);
                if (m.Op === 'start' || m.Op === 'stop') {
                    this._seq++;
                    this._epoch = m.Op === 'start' ? m.Epoch : 0;
                } else if (m.Op === 'status') {
                    const v = m.View;
                    this._status.text = v.Status;
                    this._sendFolder.setSensitive(Boolean(v.CanSendFolder));
                    this._local.text = '내 IP   ' + v.Local;
                    this._remote.text = v.IP ? '상대 IP   ' + v.IP : '등록된 기기 없음';
                    this._forget.setSensitive(Boolean(v.IP));
                    this._code.text = '확인 코드   ' + v.Code;
                    this._code.get_parent().visible = Boolean(v.Code);
                    this._mute.label.text = v.Muted ? '수신 알림 켜기' : '수신 알림 끄기';
                    this._limits.label.text = '수신 한도  (' + v.LimitTitle + ')';
                    this._pause.label.text = v.PauseTitle;
                    this._gray.set_enabled(!v.Sharing);
                } else if (m.Op === 'put') {
                    this._seq++;
                    if (m.Mime === FILES)
                        this._clip.set_content(CLIP, FILES, new GLib.Bytes(new TextEncoder().encode(m.Data)));
                    else if (m.Mime === 'text/plain;charset=utf-8')
                        this._clip.set_text(CLIP, m.Data);
                }
                this._read(process, input);
            } catch {
                this._stop();
            }
        });
    }

    _changed() {
        const process = this._process;
        const seq = ++this._seq;
        const epoch = this._epoch;
        const types = this._clip.get_mimetypes(CLIP) ?? [];
        if (types.includes('x-kde-passwordManagerHint') || types.includes('application/x-keepassxc'))
            return;
        const mime = [FILES, URI].find(t => types.includes(t));
        const emit = (format, data) => {
            if (this._process !== process || !this._epoch || this._epoch !== epoch || this._seq !== seq || !data)
                return;
            if (new TextEncoder().encode(data).length > (format === 'text' ? 131072 : 1048576)) return;
            this._send({Op: 'copy', Mime: format, Data: data, Epoch: epoch});
        };
        if (mime) {
            this._clip.get_content(CLIP, mime, (_clip, bytes) => {
                if (bytes && bytes.get_size() <= 1048576)
                    emit(mime, new TextDecoder().decode(bytes.get_data()));
            });
        } else if (types.some(t => t.startsWith('text/plain') || t === 'UTF8_STRING' || t === 'STRING')) {
            this._clip.get_text(CLIP, (_clip, text) => emit('text', text));
        }
    }

    _send(msg) {
        if (!this._process) return;
        if (msg.Op === 'copy')
            this._queue = this._queue.filter(m => m.Op !== 'copy');
        this._queue.push(msg);
        this._flush();
    }

    _flush() {
        if (this._writing || !this._process || !this._queue.length) return;
        const process = this._process;
        const data = new TextEncoder().encode(JSON.stringify(this._queue.shift()) + '\n');
        this._writing = true;
        this._output.write_all_async(data, GLib.PRIORITY_DEFAULT, null, (stream, result) => {
            if (this._process !== process) return;
            try { stream.write_all_finish(result); } catch { this._stop(); return; }
            this._writing = false;
            this._flush();
        });
    }

    _stop(signal = true) {
        const p = this._process;
        this._process = null;
        this._output = null;
        this._queue = [];
        this._epoch = 0;
        this._seq++;
        if (signal && p) {
            try { p.send_signal(15); } catch { /* already stopped */ }
        }
        this._gray.set_enabled(true);
        this._sendFolder.setSensitive(false);
        this._status.text = '서비스 중지됨, NoClip을 다시 실행하세요';
    }

    _closeService() {
        if (!this._indicator) return;
        this._stop();
        this._selection.disconnect(this._signal);
        this._indicator.destroy();
        this._indicator = this._clip = this._selection = null;
        this._status = this._local = this._remote = this._code = this._pause = this._icon = null;
        this._limits = this._mute = this._forget = this._gray = this._sendFolder = null;
    }

    disable() {
        this._activation?.unexport();
        this._activation = null;
        this._closeService();
    }
}
