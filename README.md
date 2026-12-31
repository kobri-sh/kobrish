# KobriSH

<p align="center">
  <img src="docs/logo.png" alt="KobriSH" width="160">
</p>

<p align="center">
  <b>English</b> ·
  <a href="README.ar.md">العربية</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Linux%20%7C%20Windows%20%7C%20macOS-16998A" alt="Linux, Windows and macOS">
  <img src="https://img.shields.io/badge/License-Apache%202.0-blue" alt="Apache License 2.0">
</p>

**Your servers, like folders on your computer.** KobriSH connects to your servers over SSH and puts
their files, a terminal and their health in one window.

<p align="center">
  <img src="docs/screenshots/desktop-en.png" width="820" alt="Server files and a terminal in one window">
</p>

## What you can do

- 📁 **Files**: browse a server like a folder, with your computer's files beside it. Copy, cut and paste, also
  between two servers, drag to upload or download (an interrupted transfer continues where it stopped), rename, delete and edit.
- 💻 **Terminal**: terminals in tabs, next to the files or maximized. Split a tab to see several at once.
- 🗂️ **Many servers at once**: each open server has a tab, and a search finds any of them. Sort them into categories, add
  them from a CSV file, and upload files or run a command on many together.
- 📊 **Server health**: disk, memory, CPU and latency at a glance. A dropped connection comes back by itself,
  with your files and terminals where they were.
- ⚙️ **Services**: see what runs or failed on a Linux server, start, stop or restart it, and read its log.
- 🔀 **Tunnels**: reach a database or a site that only the server can see (local, remote and SOCKS forwarding).
- 🔄 **Sync**: the same servers, keys and settings on your computers and phone, through a server of yours or
  straight over Wi-Fi.
- 🔒 **Security**: passwords and keys stay in an encrypted vault with one master password. Sync, and SSH with
  servers that support it, use post-quantum encryption.

## Get started

1. [Download](#download) and install KobriSH.
2. Choose a master password. It protects everything you save, and it can't be recovered.
3. Press **Add Servers**, enter the address, user and password or key, then **Save & connect**.

The [user guide](docs/user-guide.md) explains every screen with pictures, and lists the keyboard shortcuts.

## Download

**Version 1.0.0 Beta-7** (64-bit). Older and newer versions are on the [Releases page](https://github.com/kobri-sh/kobrish/releases).

| System | Download | Install |
|---|---|---|
| Windows 10 or newer | [kobrish-v1.0.0-beta-7-windows-setup.exe](https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-7/kobrish-v1.0.0-beta-7-windows-setup.exe) | Run it (no administrator rights needed) |
| Ubuntu / Debian | [kobrish_1.0.0-beta-7_amd64.deb](https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-7/kobrish_1.0.0-beta-7_amd64.deb) | `sudo apt install ./<file>.deb` |
| Fedora / openSUSE | [kobrish-1.0.0-beta-7.x86_64.rpm](https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-7/kobrish-1.0.0-beta-7.x86_64.rpm) | `sudo dnf install ./<file>.rpm` |
| Other Linux | [kobrish-v1.0.0-beta-7-linux-amd64.tar.gz](https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-7/kobrish-v1.0.0-beta-7-linux-amd64.tar.gz) | Unpack and run `./install.sh` (or just `./kobrish`) |
| macOS | [kobrish-v1.0.0-beta-6-macos.dmg](https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish-v1.0.0-beta-6-macos.dmg) | Open it and drag the app to Applications |

Windows and macOS may warn you the first time, because the beta isn't signed yet. On Windows choose **More info**,
then **Run anyway**; on macOS allow it under **System Settings > Privacy & Security**.

The app tells you when a new version is out. Install it over the old one; your servers and settings stay.

**On a phone?** KobriSH for Android is coming to Google Play.

## Build from source

Needs Go 1.27 or newer.

```sh
go run ./cmd/kobrish                # run it
go test ./...                       # run the tests
scripts/build.sh linux windows      # build packages into build/
```

## License

KobriSH is licensed under the [Apache License 2.0](LICENSE).

It is built on [Gio](https://gioui.org), [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto),
[pkg/sftp](https://github.com/pkg/sftp), [Charm cvt](https://charm.land/cvt), the Noto fonts and other open-source
projects. Their licenses are in [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt), which comes with every download.
