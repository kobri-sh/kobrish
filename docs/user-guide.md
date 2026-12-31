# KobriSH user guide

<p align="center">
  <b>English</b> ·
  <a href="user-guide.ar.md">العربية</a>
</p>

KobriSH lets you work on your servers over SSH: browse and move files, type in terminals, forward ports and
see how each server is doing. It runs on Linux, Windows, macOS and Android.

This guide covers the computer and the phone versions. Where they differ, it says so.

## Contents

1. [First start: the master password](#1-first-start-the-master-password)
2. [Add a server](#2-add-a-server)
3. [The home page](#3-the-home-page)
4. [Files](#4-files)
5. [Terminal](#5-terminal)
6. [SSH keys](#6-ssh-keys)
7. [Tunnels](#7-tunnels)
8. [Transfers](#8-transfers)
9. [Settings](#9-settings)
10. [Sync between devices](#10-sync-between-devices)
11. [Keyboard shortcuts](#11-keyboard-shortcuts)
12. [Your data](#12-your-data)
13. [When something goes wrong](#13-when-something-goes-wrong)

The pictures show a computer unless they say "phone". Every picture is also in Arabic in the Arabic guide.

## 1. First start: the master password

The first time KobriSH opens, it asks you to choose a **master password**, then **Create vault**. The password
must be at least 8 characters long.

Everything you save in KobriSH is kept in an encrypted vault on your device: servers, passwords, keys, tunnels
and settings. The master password opens it.

![The first start: choose a master password and press Create vault](guide/en-01-create.png)

> **There is no way to recover the master password.** If you forget it, the only way back in is
> **Forgot password?** on the lock screen. It resets the app and deletes everything saved in it. Files you
> downloaded are not touched.

Each later start shows the **Locked** screen. Enter the password and press **Unlock**.

On a phone with a fingerprint sensor (Android 9 or newer) KobriSH asks once, after you make the password, whether to
unlock with your fingerprint. You can then use either one, and change your mind in **Settings › Security › Unlock with
fingerprint**. The app never sees your fingerprint: the phone checks it and
only then lets the app open the vault. If the fingerprints on the phone change, it asks for the master password
again, so don't forget it.

![The Locked screen](guide/en-02-unlock.png)

## 2. Add a server

Press **Add Servers** (in the bar at the side on a computer, in the ☰ menu on a phone). On phones, 7 servers can be saved without [KobriSH Pro](#on-phones-kobrish-pro). Under **One server**, fill in:

| Field | What to enter |
|---|---|
| Name (optional) | A label such as "Web server". Empty means the address is shown. |
| Host | Only the name or IP address, for example `example.com` or `192.168.1.10`. |
| Port | Usually `22`. |
| Connect through | **Directly**, or the network of a gateway ([Through another server](#through-another-server)). |
| User | The account on the server, for example `demo`. |
| Authentication | **Password**, **Key** or **SSH agent** (see below). |
| Start folder (optional) | The folder to open first. Empty means your home folder. |

- **Password**: type it, or leave it empty to be asked each time you connect. If the server refuses the saved password,
  KobriSH asks for the right one at once and can save it. The old one is replaced only after the new one has worked.
- **Key**: choose one of your saved keys, or make or import one ([SSH keys](#6-ssh-keys)).
- **SSH agent** (computers): uses the keys of the SSH agent already running on your computer.

Press **Save & connect**.

![The Add Servers page](guide/en-03-add-server.png)

### Many servers from a file

**Add Servers › Several servers** adds them all at once, from a table that you fill in:

1. **Save the example file** gives you a table with two examples.
2. Open it in Excel or another spreadsheet program and put your servers in place of the examples: name, address, port, user and
   category. Only the address is needed.
3. Save it as CSV and press **Choose the file**.

KobriSH shows every row first: new, already saved, or with a mistake. The examples are left out if they are still there. Type the user
and the password once for all, or choose a key, then add them. Passwords don't go in the file: a password column is not read, and what
you type is kept in the vault. On phones this is part of [KobriSH Pro](#on-phones-kobrish-pro).

![Several servers: the three steps, with the table to fill in](guide/en-03b-several-servers.png)

### Exporting servers

**Export to a file…** saves servers as a CSV file that KobriSH on another device adds as described above:

- **One server:** its **⋮** menu on the home page
- **A category:** the **⋮** beside its name
- **Some servers:** select them, then open the menu
- **All of them:** **Add Servers › Several servers**, then **Export all servers** at the end

The file has the name, address, port, user and category of each server. Passwords and keys are never in it. Gateways, tunnels and saved folders aren't in it either. The file isn't encrypted: send it only to people
who may know these addresses. On phones one server is free, and several at once are part of [KobriSH Pro](#on-phones-kobrish-pro).

### Through another server

Some servers can only be reached from another one, for example those in an office network behind a single server that you can log in to.
That server is their **gateway**. Save it like any other, then open **Gateways** (at the side on a computer, in the ☰ menu on a phone):

1. Press **New network**, name it, and choose the gateway.
2. Press **Choose** in its card and tick the servers behind it.

The same choice is under **Connect through** in each server's **⋮** menu and form, and for a whole category in its **⋮** menu.

- **Several gateways:** a network can have up to 3. They are tried in order, and the next one is used when one doesn't answer. Drag them
  to change the order, or use **Make it the first** in the **⋮** menu.
- **Another gateway instead:** **⋮** > **Replace with another server…** changes it for all servers behind it at once.
- **A gateway behind another one:** when this device can't reach a gateway by itself, choose the other network in its form under
  **Connect through**, or tick it under **Choose** in the other network. KobriSH then goes through both. This helps when only one of
  your devices has the VPN. There can be two gateways in a row.
- **Only when needed:** KobriSH tries to connect directly first, and uses the gateway only if that fails. It does so with servers it has
  connected to before, and only if the fingerprint is the server's. Turn it off to always go through the gateway.
- Enter the address of a server as the gateway uses it, for example `192.168.10.21`.
- KobriSH connects to the gateway by itself, without a tab, and uses one connection to it for all the servers behind it.
- The gateway only passes the connection on. It sees neither your passwords for the other servers nor what you do there, and
  KobriSH checks the fingerprint of each server as usual.
- This device has to reach the first gateway by SSH, and the SSH settings of every gateway have to allow
  forwarding (`AllowTcpForwarding`, on by default).

On phones one server behind one gateway is free. More servers or gateways are part of [KobriSH Pro](#on-phones-kobrish-pro).

### Important servers

Turn on **Important server** in the form for one where a mistake is costly. A red bar then shows over its files and
terminals, and KobriSH asks more:

- Deleting its files, or the server itself from KobriSH, needs the server's name typed.
- Pasting several lines into its terminal shows them first, since each could run as a command.
- [Running a command on several servers](#commands-on-many-servers) needs its name typed when it is one of them.

It doesn't watch what you type: a command such as `rm` in the terminal runs as always.

### The first connection

The first time you connect to a server, KobriSH shows **Unknown server** with the server's fingerprint. Check
it with the server's owner if you can, then press **Trust & connect**. KobriSH remembers the server's key from
then on.

![Unknown server, with the fingerprint and Trust & connect](guide/en-04-host-key.png)

If a server you trusted shows a different key later, you see **Host key changed!**. This can mean someone is
intercepting the connection. Press **Replace & connect** only if you know the key was changed on purpose, for
example after the server was reinstalled.

## 3. The home page

The home page lists your servers, by category and with the pinned ones first. The magnifier at the top finds one quickly.

On a phone the open servers are in a row above them: tap one to go to it.

![The home page with a connected server](guide/en-05-home.png)

Each server card has a menu (⋮, or a right-click on a computer) with:

- **Browse files** and **Open terminal**
- **Edit**
- **Connect through…**: has it [connect through a gateway](#through-another-server), or directly again
- **Move to category**: puts the server in a group, moves it to another, or back to **General**
- **Duplicate**: a copy to change, handy for similar servers
- **Export to a file…**: saves it as a [CSV file](#exporting-servers)
- **Pin to top**: the server comes before the others and gets a star
- **Select**: starts a selection with this server
- **Disconnect** and **Delete**, always last and in red

A dot beside a server's name shows its connection: green is connected.

### Several servers at once

On the home page, hold a server to select it, then tap the others. On a computer, Ctrl+click
adds one server and Shift+click everything up to it. Then you can:

- **Connect** or **Disconnect** all of them. Connecting opens no terminals. On phones without Pro, up to 5 servers are
  connected at once
- **Delete** them. KobriSH shows their names and asks first. If you use sync, your other devices delete them too
- from the menu, move them to a category, export them to a file, pin them to the top or unpin them

**Select All** takes every server on the page, also in categories whose servers are hidden. Back, or Esc on a computer, ends the selection.

### Categories

On the home page, **New category** makes a group with any name you like: clients, work, home. Put a server in
one from its menu or its edit page, and move it to another the same way. Servers you leave out are under **General**. Tap a category's name to hide or show its servers, or **Hide all servers** above the list for all of them. They are hidden at first, and what you show or hide stays so, also after closing KobriSH; each device remembers its own. Deleting a category never deletes its servers.

**General** always comes first. On a computer, drag the other categories up or down to put them in order, and the servers inside a category too.
On a phone, use **Move up** and **Move down** in the **⋮** menu. Servers pinned to the top stay above the others.

The **⋮** beside a category, **General** too, has:

- **Connect all**: connects to every server in it, without opening terminals. The category then shows how many are connected
- **Rename**, but not for **General**
- **Connect through…**: has all of them [connect through a gateway](#through-another-server), or directly again
- **Export to a file…**: saves its servers as a [CSV file](#exporting-servers)
- **Select its servers**: starts a selection with all of them
- **Ping all**: pings each server in the category and shows how long the answer took. Those that didn't answer come first at the end;
  click or tap one to see its replies. A server behind a gateway can't be pinged, so its SSH port is tried from the gateway.
- **Disconnect all**: disconnects them and closes their tabs. KobriSH asks first if files are being copied or something is running there
- **Delete**, but not for **General**

Sync carries the categories to your other devices. On phones, categories are part of [KobriSH Pro](#on-phones-kobrish-pro).

![The home page with two categories](guide/en-05b-categories.png)

### The state of a server

Once connected, the server's files page shows its state: disk, memory, CPU, how long it has been running, and
the latency (the time a message takes to get there and back). At first this is one line with disk, memory and CPU: click
or tap it to open the whole card, and again to close it. KobriSH remembers your choice. The disk's bar turns red from 90%. In a
low window, or with the phone on its side, there is only the line. The terminal page shows CPU and memory in a strip.

If a server can't be reached, its page shows **Retry** and **Edit**, so you can fix the address or password, and
**Check connection**, which finds out why. It looks up the address, sends four pings, whose
replies you see and can copy, and tries the SSH port. Then it says in plain words what is wrong: for example that SSH isn't
running, that a firewall blocks the port, or that you may need a VPN. For a server behind a gateway it checks the gateway
first, then the server's port from there. The server gets no user name or password, and nothing goes on once you close it.

**Ping** in a server's **⋮** menu sends only the four pings and shows the replies. If nothing answers, **Check connection** is right below
them. Many servers don't answer pings although they work.

If you
change the address, user or login of a connected server, KobriSH asks whether to connect again with it.

### Switching between servers

Each open server has a tab at the very top of the window, as in a browser (on phones, a row at the top of the home page, and of the files and the terminal from two servers on). Its **×** disconnects; on a phone it is on the open tab and on servers that are not connected. Click a tab to
go to that server: its folder and terminals are as you left them. An important server's tab is red.

- **×** disconnects. KobriSH asks first if files are being copied or something is running in a terminal there.
- Drag a tab to put it in another place. The order stays when KobriSH starts again.
- A right-click on a tab (or a click on the one shown) opens its menu, with **Services** and **Pin its tab**.
- When there are more servers than fit, the ones you used last keep their tabs. **All servers** lists the rest: type
  part of a name, address or category, and press Enter. Servers that lost their connection come first, with **Reconnect all**.
- Ctrl+Tab goes back to the server you used before. On a phone's terminal page the row makes room for
  the keyboard; tap the server's name then.

**Search:** the magnifier at the top (Ctrl+Shift+K) finds open servers, saved servers and saved folders. Type a part of the
name or address and press Enter to go there. The lists start folded: a click on **Open servers**, **Saved servers**, **Saved folders** or a
category shows or hides them, and it stays so. Typing finds what is folded too. Other long lists to choose from, such as categories,
networks, keys, saved folders and the server of a tunnel, fold behind an arrow in the same way and have a search of their own.

On Windows and Linux, drag the empty part of the bar to move the window; a double-click maximizes it. If you prefer the title
bar of your system, turn on **System title bar** in the settings, under Appearance.

![The tabs of the open servers, and the list with its search](guide/en-10b-servers.png)

### Services

**Services** (in a server's menu, and in the terminal's) lists what runs on a Linux server with systemd: failed services
first, then the running ones. Open one to **Start**, **Stop** or **Restart** it and to read the last 200 lines of its log;
the terminal icon follows the log live. Starting and stopping use `sudo`, as saving a system file
does.

KobriSH warns you before stopping a service your own connection may depend on, such as `ssh`. On phones this is part of
[KobriSH Pro](#on-phones-kobrish-pro).

**Moving around**

- **Computer:** the tabs at the top lead to the open servers, and the bar at the side to Home, Key Manager, Tunnels, Gateways, Transfers,
  Commands, Add Servers and Settings. A narrow window has Files and Terminals in that bar too. For more room, turn on **Hide the side bar** in the settings, or press Ctrl+Shift+B:
  it then comes out when the pointer touches the edge of the window.
- **Phone:** the bar at the bottom leads to Home, Files, Terminals and Settings. The ☰ menu at the top has Key Manager, Tunnels,
  Gateways, Transfers, Commands, Add Servers and Lock.

## 4. Files

### Server and local files

- **Computer:** the server's files and your computer's files can be side by side. The local pane starts
  minimized to a strip; click it to open it. Each pane has buttons to **Minimize** it to
  a strip and to **Maximize** it over the whole page, as the terminal has. A double-click on its title or F11 also maximizes it and
  puts it back.
- **Phone:** a **Server / Local** switch at the top chooses which files are shown. On Android, the first time
  you open the local files, press **Allow access** and turn on access to all files.

The pane you used last has a green border. Ctrl+F (or the magnifier in the pane) finds files in its
folder by name, and Ctrl+L lets you type a path.

![A server's files, with its state at the top and a terminal beside them](guide/en-06-files.png)

![The server's files and the computer's files side by side](guide/en-06b-local.png)

| Phone |
|---|
| <img src="guide/en-23-phone-files.png" width="300" alt="Files on a phone"> |

### Moving through folders

- Open a folder with a double-click (a tap on phones). If you prefer one click, turn on **Open folders with one click** in
  [Settings](#9-settings).
- **Back** and **Forward** go through the folders you visited, and the arrow up goes **up one folder**. The side buttons of a
  mouse work too, and on Android the phone's Back.
- **Type a path:** click the empty part of the path bar, the pencil, or press Ctrl+L. Type the path and press
  Enter.
- **Saved folders:** the bookmark beside the path lists the folders you saved on this server; click one to go there.
  On a computer the terminal goes there too; if a command is running in it, a new tab opens in that folder.
  **Save this folder** adds the open one, and **Remove from saved folders** takes it out. Both are also in the ⋮ menu of a
  folder. The home page has them too, under each server: the folder button on its card (on a phone, the line below it) lists them, and a click opens one.
  To take one off the list, press its × on a computer, or its ⋮ on a phone; the folder on the server stays. To change their order, drag one up or
  down on a computer, or use **Move up** and **Move down** in its ⋮ menu on a phone. On a computer, the search at the top finds the saved folders of all servers. On phones they are part of [KobriSH Pro](#on-phones-kobrish-pro).
- **Search in this folder**, **Sort by** name, size, type or date, and **Show hidden files** are in the
  toolbar and its menu.

### Working with files

- **New file or folder**: the "+" button on a phone, the menu (⋮) above the files on a computer.
- **Select** files with the check box beside each one, or by holding a file. On a computer a click
  selects one file, Ctrl+click adds one or takes it out, and Shift+click selects everything up to it. The bar then shows how many are selected, with **Download** (or **Upload** for local files),
  **Rename** and **Delete**. On phones **Copy** and **Cut** are there too.
- **Copy, cut and paste:** copy or cut files from their menu, from the bar on phones, or with Ctrl+C and Ctrl+X, open another folder and paste them there. That
  folder can be on the same server, on another server or on this device. On phones, copying from one server to another is part of
  [KobriSH Pro](#on-phones-kobrish-pro). If a name is taken, KobriSH asks whether to keep both, replace
  it or skip it. Files that were cut are deleted from their old place only once they are copied.
- **Files made in the terminal** show up in the list when the command ends (with bash 5.1 or newer, or zsh, on the server). Otherwise press **Refresh** or F5.
- **Drag** files from one pane into the other to copy them there (computers).
- A small arrow on an icon marks a link to another file or folder, and a red mark a link to something that isn't there.
- A file's menu also has **Properties** and **Permissions** (change who can read, write and run it), **Copy path**,
  **Save this folder** and **Open terminal here**.
- **Upload:** select files in the local pane and press **Upload**, or press **Upload from device** (the
  paperclip) in the server pane and pick one or more files.
- **Download:** KobriSH asks where to save, and suggests the folder used last. To always save in the same folder, tick
  **Always save here without asking**, or turn on **Always save in the download folder** in [Settings](#9-settings).

![Three files selected: the bar shows Download, Rename and Delete](guide/en-07-select.png)

![A file's menu](guide/en-08-file-menu.png)

### Editing and opening files

- **Edit** opens a text file in the built-in editor. Files over 2 MB and files that aren't text can't be
  edited there. If you leave with unsaved changes, KobriSH offers to save them (Enter saves). On a keyboard, Tab indents the line or the
  selected lines. The lines are numbered. Search with Ctrl+F or the magnifier: Enter goes to the next match, Shift+Enter
  to the previous one. In a long file, drag the scroll bar, or press Ctrl+End for the last line and Ctrl+Home for the first.
- **Computer:** a double-click opens text files, such as settings, in the built-in editor, and other files and large text
  files (over 256 KB) in your usual app. For a text file, **Open in another app** is in its menu. When you save a file in another app,
  KobriSH asks **Save changes to the server?**. Press **Upload** to send it back, or **Not now**. If the file
  also changed on the server in the meantime, it warns you before replacing it. Programs and scripts are never
  run.
- **On an Android phone** tap a file and choose **Open**: pictures, PDF files and the like open in the phone's apps. The other
  app gets that one file only. The question about uploading comes when you return to KobriSH, also if the phone closed it meanwhile.
  Files over 20 MB are downloaded only after asking, and app packages (`.apk`) are never opened.

![A text file in the built-in editor](guide/en-09-editor.png)

**System files.** If you aren't allowed to change a file, **Save with sudo?** appears. KobriSH asks for your sudo
password each time and never keeps it. The file keeps its owner and permissions, and the old text stays beside it in a
hidden file such as `.nginx.conf.20260105-101500.bak`, which you can delete. This needs `sudo` on the server and an
account that may use it.

If somebody else saved the file while you had it open, KobriSH asks before replacing what they wrote.

### The transfer queue

Uploads and downloads go into a queue at the bottom. Several files are copied at the same time. A transfer
that was cut off continues where it stopped, and each one can be cancelled. **Clear finished** empties the list.
On a computer it is one line with the progress of all: click it to see each file, and it stays so. The queue goes away by itself a few seconds after everything has succeeded.
The **Transfers** page keeps the history.

## 5. Terminal

### Opening a terminal

Press **Open terminal** on a server, or the terminal button on its files page. If a terminal is already open,
KobriSH takes you back to it. **Open terminal here** on a folder starts a new one in that folder.

On a computer, every server opens with a terminal in a panel next to its files. The panel has buttons to
**Move to the bottom** or **Move to the side**, to **Minimize** it to a strip and to **Maximize** it. Click the strip to get it back;
what runs in it goes on meanwhile. At first it is
as wide as the files. Drag its edge to change its size, and double-click the edge to go back.

![The terminal panel at the bottom, with two tabs](guide/en-10-terminal.png)

### Tabs

- **+**, or Ctrl+Shift+T, opens a new tab in the same folder.
- **Rename a tab:** double-click or right-click it on a computer, or hold it on a phone, then choose
  **Rename Tab**. Leave the name empty to go back to the server's name and the tab number. Names last until
  you close the app, and survive a reconnect.
- A tab closes by itself when you type `exit`. If the connection drops, the tab stays and comes back with
  the connection.

### Split a tab (computer)

A tab can show several terminals side by side and above each other, all on the same connection:

- Right-click the terminal and choose **Split Right** (Ctrl+Shift+E) or **Split Down** (Ctrl+Shift+O). The new part
  starts in the same folder.
- Click a part, or press Alt with an arrow key, to type in it. A green line above it shows which one has the keyboard.
- Drag the edge between two parts to change their sizes; double-click it for equal halves.
- **Maximize This Part** (Ctrl+Shift+X) lets one part fill the tab; the others go on running. The same keys, or the mark
  like **1/3** at the top, bring them all back. F11 makes the whole terminal larger.
- **Close This Part** (Ctrl+Shift+W), or `exit`, closes one part. The × of the tab closes all of them.

The parts come back after a lost connection, and when KobriSH starts again.

### Copy, paste and the menu

The terminal works like GNOME Terminal:

- Select text with the mouse, then **Copy** with Ctrl+Shift+C. Paste with Ctrl+Shift+V. Selecting alone
  doesn't copy; the middle mouse button pastes the last selection.
- Right-click opens the menu: **Copy**, **Paste**, **Select All**, **Copy screen**, **Find…**,
  **Read-Only**, **Zoom In**, **Zoom Out**, **Normal Size**, **Full Screen**, **New Tab**, **Close Tab**,
  **File Manager** and **Preferences**.
- Ctrl+click a link to open it, or right-click it for **Open Link** and **Copy Link**.
- Programs that use the mouse, such as tmux, vim and htop, get your clicks and scrolling. Hold Shift to
  select text in them.

### On a phone

- A row above the keyboard has **ESC**, **TAB**, **CTRL**, **ALT**, the arrows, **HOME**, **END**,
  **PGUP**, **PGDN** and common symbols such as `|` `/` `-` `~`. Tap **CTRL** or **ALT**, then a letter.
- Hold a word to select it and open the menu.
- Drag a finger to scroll, in tmux and vim too.

<img src="guide/en-24-phone-terminal.png" width="300" alt="A terminal on a phone">

### Several terminals at once

On a computer, start KobriSH a second time to open another window. Both windows share the same servers,
settings and master password, and a change in one shows in the other.

## 6. SSH keys

A key lets you sign in without typing a password. Open **Key Manager** (on a phone in the ☰ menu).

- **New key**: pick a name and a type. **Ed25519 (recommended)** suits almost every server.
  **Post-quantum** keys stay safe from future quantum computers too, but the server needs OpenSSH 10.6 or newer.
- **Import key**: paste a private key, **Load from file**, or on a computer pick one of the **Keys found in
  ~/.ssh**. The key itself isn't shown, only its type and fingerprint. Enter the passphrase if it asks for one. A key you already saved isn't added twice.

The keys are sorted by name, and each says how many servers use it. With more than 8 there is a search by name, type or fingerprint.

Each key's menu has:

- **Install on server**: adds the key to a server's allowed keys, so you can use it to sign in there. KobriSH then
  tries the key and offers to use it for that server from now on. The saved password stays.
- **Copy public key**: to paste into a hosting panel or send to a server's administrator.
- **Copy private key**: anyone who has it can sign in to your servers, so only paste it somewhere safe.
- **Delete**: servers that used the key will need another one.

![Key Manager](guide/en-11-keys.png)

![Import key, with a key found in ~/.ssh](guide/en-12-import-key.png)

## 7. Tunnels

A tunnel forwards a port through one of your servers. Open **Tunnels** and press **New tunnel**:

| Type | What it does | Example |
|---|---|---|
| **Local** | A port on this device leads to a host the server can reach. | Open a database that only the server can reach, at `localhost:5432`. |
| **Remote** | A port on the server leads back to a host this device can reach. | Show a site running on your computer to the server. |
| **SOCKS proxy** | A SOCKS5 proxy on this device that sends traffic through the server. | Browse as if you were at the server. |

Fill in **Via server**, the **Listen port** (and **Listen address** if needed), and, for Local and Remote, the
**Target host** and **Target port**.

- The switch on each tunnel starts and stops it. A tunnel that was running when the connection dropped starts again
  when it is back.
- **Start when connected** starts the tunnel every time you connect to its server.
- A running tunnel shows how many connections are open and how much data has passed.

![Tunnels](guide/en-13-tunnels.png)

## 8. Transfers

**Upload** sends files to one server or to many, also to servers that aren't open: KobriSH connects to each one, uploads and
disconnects. Choose the files and the folder on the servers, then tick the servers, by category or with the search. The folder has to
be there: KobriSH doesn't make it. **If the name is taken** says what happens to a file that is there already.

**History** has your uploads and downloads, with a search. An upload to many servers is one line: press it to see where it failed and to
try those again. The bin empties the history.

On phones, uploading to more than one server at once is part of [KobriSH Pro](#on-phones-kobrish-pro).

![Upload: the files, the folder and the servers](guide/en-15-transfers.png)

![The history, with uploads to several servers](guide/en-15b-history.png)

### Commands on many servers

The **Commands** page runs one command on all the servers you tick. On phones it is part of [KobriSH Pro](#on-phones-kobrish-pro).

- **Try it on one server first** is on at the start: you see the result and then decide about the others.
- Servers with the same output are shown together, and those that failed come first, with the reason.
- The output is never saved. It stays on the page until you close KobriSH or run another command.
- The command gets no input, so programs that ask for something or stay open, such as `top`, don't work, nor does `sudo` with a password.

![A command's results: the failed server first, the same outputs together](guide/en-15c-commands.png)

### Working with many servers

This is the same for uploads and commands:

- **One by one** is chosen at the start: each server begins when the one before it is done. With **Concurrent** several work at once, and the
  others wait: type how many under **Servers at the same time**. Above 50, KobriSH asks before it starts. A large number uses more battery
  and memory. Uploads and commands each keep their own choice.
- **Hide all servers** and **Show all servers** fold the categories. All are hidden at first; what you show or hide stays so, on each of the two pages
  separately. A search looks in hidden categories too.
- Servers you connect to for the first time are shown on one page with their fingerprints, to check before you trust them. A server
  whose key has changed is refused. [Important servers](#important-servers) ask one by one.
- If the first 10 servers all fail, the work stops and KobriSH asks whether to go on.
- The arrow beside a server, a command or an upload hides or shows its result, **Hide all results** and **Show all results** do it for all. At first
  only those where something failed are open. Once you use **Show all results**, later results start open too, until you hide all of them. Of a long output you see the end: **Show all output** shows more.
- Back leads from the results to what you had chosen, to change it and start again. **Last result** at the top opens the results again.
- **Clear all** empties the page once the work is over: the commands or files you chose, and the results. Nothing changes on the servers, and
  uploads stay in **History**.
- You can leave the page: the work goes on. **Stop** ends it, and **Retry failed** repeats only those.
- KobriSH uses the connection of a server that is open, and closes the others when they are done.

### Different work for different servers

To upload other files to other servers, or run another command, press **Other files** or **Another command** beside the main button. What you
had chosen folds into a line, and the new one opens below it. A new command starts with the servers of the one before it. Click a line to
open it again and change it, or remove it with ×. Then start them all together. There can be up to 5, with any number of servers in each.

- **One by one**, or the number of **Servers at the same time**, counts for all of them together.
- A server that is chosen more than once gets them one after the other, in the order of the list.
- With **Try each command on one server first**, each command runs on one of its servers. KobriSH then shows which command goes to how
  many servers, and asks before it goes on.
- Each has its own results, with **Stop** and **Try again**. If its first 10 servers all fail, only that one waits for you.
- They aren't saved when KobriSH closes.

![Two uploads, each with its own files and servers](guide/en-15d-groups.png)

## 9. Settings

| Section | Settings |
|---|---|
| **Appearance** | **Language** (System, English, العربية), **Theme** (System, Light, Dark). On a computer: **System title bar**, **Hide the side bar** and **Hide the scroll bars**. |
| **Terminal** | **Terminal font size**; **Terminal colors**: background, text, cursor, selection and the 16 colors of the palette. Tap any color to pick a new one, or type a code such as `#1E1E2E`. **Reset colors** brings back the defaults. The colors apply to all servers. |
| **Files** | **Show hidden files**, **Confirm before deleting**, **Parallel transfers** (how many files are copied at once), **Folder item counts** (Always, Wi-Fi only or Off), **Open folders with one click**, **Download folder** and **Always save in the download folder** (computers). |
| **Connection** | **Keep-alive interval** (how often KobriSH checks the connection and measures latency); **Go back to open servers** (at the start, KobriSH connects to the servers that were open when you closed it, in the same folders and with the same terminals. Commands that were running don't start again, and a server without a saved password asks for it once you open its tab. With several windows, only the first one does this); **Close in background** (phones: closes connections after a while in the background and reconnects when you return, with terminals back in their folders); **Known hosts** (the servers you trusted; tap one to **Forget** its key). |
| **Sync** | **Sync between devices**: see [Sync between devices](#10-sync-between-devices). |
| **Security** | **Auto-lock** (lock after a time without use, or Never), **Change master password**, **Unlock with fingerprint** (phones), **Lock** (lock now; Ctrl+Shift+L on a computer). |
| **About** | Version, **Check for updates** (computers, once a day), **Check now**, **Privacy policy**, and **Reset app**. |

When a new version is out, a computer shows a message and a row in **About** with a link to the download page.
Install the new version over the old one; your servers and settings stay.

![Settings](guide/en-16-settings.png)

## 10. Sync between devices

Sync keeps your servers, keys, tunnels, saved folders and settings the same on your computers and phone. Each
device keeps its own master password. Transfers, the download folder and the terminal panel's place stay
on each device.

Everything is encrypted before it leaves the device. There is no KobriSH server: the data goes either to a
server of yours or straight to the other device over Wi-Fi.

Open **Settings › Sync › Sync between devices**. The menu offers:

![The sync menu: through one of my servers, over Wi-Fi, or join a nearby device](guide/en-17-sync-menu.png)

### Through one of your servers

Choose **Through one of my servers**, then the server to **Keep the sync file on**. KobriSH keeps one encrypted
file there (**File on the server**, `.kobrish/sync.bin` in your home folder unless you change it). Leave
**Sync code** empty and press **Start**.

KobriSH then shows the **Sync code**, as a QR code and as text. On each other device, add the same server, open the
same menu, choose the server and enter the code. On an Android phone, **Scan QR code** reads it with the camera
instead: the phone asks for the camera then, and the picture is never saved or sent. Keep the code private: anyone with the code and access to the file can read your data.

![The sync code](guide/en-18-sync-code.png)

After that, KobriSH syncs by itself a few seconds after each change, every 10 minutes while it is open, and when
you come back to it. **Sync now** syncs at once; **Show sync code** shows the code again; **Turn off sync** stops
syncing on this device and leaves your data and the file as they are. If two devices changed the same server,
changes to different fields are both kept; for the same field, the device that syncs last wins. Nothing is
doubled. When a device joins and already has one of the servers, the login and name of the devices that sync stay.

### Over Wi-Fi, without a server

Both devices must be on the same Wi-Fi network.

1. On the first device, choose **Over Wi-Fi, without a server** (or **Add a device over Wi-Fi** if it already
   syncs). It waits for the other device.
2. On the other device, choose **Join a nearby device over Wi-Fi**. The first device shows up; choose it. If it
   doesn't, type the address shown on the first device (for example `192.168.1.5:40000`) and press **Connect**.
3. Both devices show an 8-digit number. If the numbers are the same, press **Numbers match** on both. If they
   differ, press **They differ**: someone may be in between.

![Add a device: waiting for the other device](guide/en-19-wifi-offer.png)

![Add a device: the number to compare](guide/en-20-wifi-number.png)

Later, **Sync with nearby devices** syncs with your paired devices whenever both have that window open on the
same Wi-Fi. A device that syncs through a server can add devices over Wi-Fi too.

To keep devices in step when they aren't on the same Wi-Fi, choose **Also through one of my servers** in the sync
menu of a device that syncs over Wi-Fi only, then the same server and path on your other devices. They stay paired.

The Wi-Fi connection uses post-quantum encryption (ML-KEM-1024 with X25519, AES-256), so recorded traffic
stays safe even from future quantum computers.

### On phones: KobriSH Pro

On a phone, **KobriSH Pro** unlocks these; the rest is free:

| | Without Pro | With Pro |
|---|---|---|
| Sync between devices | Free for 30 days from your first sync | Yes |
| [Categories](#categories) | One plain list | Yes |
| [Services](#services) | No | Yes |
| [Saved folders](#moving-through-folders) | No | Yes |
| Saved servers | 7 | Any number |
| Servers connected at the same time | 5 | Any number |
| [Servers behind a gateway](#through-another-server) | 1 | Any number |
| [Servers from a CSV file](#many-servers-from-a-file) | No | Yes |
| [Exporting servers to a file](#exporting-servers) | One at a time | Any number |
| [Uploading to several servers at once](#8-transfers) | One server at a time | Yes |
| [Commands](#commands-on-many-servers) | No | Yes |
| [Copying from one server to another](#working-with-files) | No (on one server, and with the phone: yes) | Yes |

You pick the amount (from US$2.99), paid once through the app store, and every amount unlocks the same Pro for good.
**Settings › Sync › KobriSH Pro** offers it from the start and says how many free days of sync are left. KobriSH
reminds you once, three days before they end. On a new phone with the same Google account, open that page once and Pro
unlocks by itself.

Without Pro nothing is lost: your data stays on the phone, and categories and saved folders that came from your computer are kept until
you unlock them. If you have more than 7 servers, or sync brings more, all of them stay and work: only adding another one
needs Pro. Several terminals on one server count as one connection, and KobriSH never closes a connection to
make room: it asks which one to disconnect.

| Before the first sync | After the free days |
|---|---|
| <img src="guide/en-21-phone-sync.png" width="300" alt="The sync menu on a phone, with the free-trial note"> | <img src="guide/en-22-phone-pro.png" width="300" alt="KobriSH Pro: pick the amount you like"> |

## 11. Keyboard shortcuts

### Terminal

| Keys | Action |
|---|---|
| Ctrl+Shift+C / Ctrl+Shift+V | Copy / paste |
| Ctrl+Shift+T / Ctrl+Shift+W | New tab / close the tab, or a part of a split one |
| Ctrl+Shift+E / Ctrl+Shift+O | Split right / down |
| Ctrl+Shift+X | Maximize a part of a split tab / show all parts again |
| Alt + arrows | Go to another part of a split tab (Mac: ⌥⌘ + arrows) |
| Ctrl+PgUp / Ctrl+PgDn, Alt+1…9 | Switch tabs |
| Ctrl+Shift+F | Find |
| Ctrl + / Ctrl − / Ctrl 0 | Text size |
| F11 | Full screen |
| Shift + drag | Select text while tmux or vim uses the mouse |
| Ctrl + click | Open a link |

### File lists (click in the list first)

| Keys | Action |
|---|---|
| Ctrl+C / Ctrl+X / Ctrl+V | Copy / cut / paste |
| ↑ / ↓, PgUp / PgDn, Home / End | Move (with Shift: select) |
| Enter | Open |
| The first letters of a name | Go to it |
| Alt+← / Alt+→ | Back / forward |
| Backspace, Alt+↑ | Up one folder |
| F2 / Delete | Rename / delete |
| Ctrl+Shift+N | New folder |
| Alt+Enter | Properties |
| F11 | Maximize, and back |
| Ctrl+A / Esc | Select all / none |
| F5 | Refresh |
| Ctrl+F | Find in this folder |
| Ctrl+L | Type a path |

On a Mac, use ⌘ in place of Ctrl; ⌘⌫ deletes and Ctrl+Tab stays Ctrl+Tab.

### Built-in editor

| Keys | Action |
|---|---|
| Ctrl+S | Save |
| Ctrl+F | Find |
| Enter, F3 / Shift+Enter, Shift+F3 | Next / previous match |
| Ctrl+Home / Ctrl+End | First / last line |
| Tab | Indent |

### Everywhere

| Keys | Action |
|---|---|
| Ctrl+Tab | The server used before |
| Ctrl+Shift+K | Search servers and saved folders |
| Ctrl+Shift+B | Hide or show the side bar |
| Ctrl+Shift+L | Lock KobriSH |
| Esc | Close a dialog or menu, clear the selection |

## 12. Your data

- Everything is kept on your device, in the encrypted vault, protected by your master password. KobriSH sends
  nothing anywhere, except the daily update check on computers, which only asks the release page for the latest
  version number (you can turn it off), and the encrypted sync data, when you turn sync on, to your own server
  or your other device.
- Where the files are:
  - **Linux:** `~/.config/kobrish`
  - **Windows:** `%AppData%\kobrish`
  - **macOS:** `~/Library/Application Support/kobrish`
  - **Android:** inside the app; uninstalling removes it.
- **Reset app** (in Settings > About, or **Forgot password?**) deletes everything the app keeps. Downloaded
  files stay.
- Uninstalling on Windows asks whether to delete your saved data too; the answer is No unless you choose Yes.

## 13. When something goes wrong

| Message | What to try |
|---|---|
| Authentication failed | Check the user name and the key. Edit the server from its card. |
| Server address not found | Check the spelling of the host. Enter only the name or IP, no `user@` or `:port`. |
| Connection refused / The connection timed out | Check the port, and that the server is on and SSH is running. |
| The network or the server can't be reached | Check your internet connection or VPN. |
| “…” doesn't let connections to other servers through | On the gateway, `AllowTcpForwarding` is off in `sshd_config`. Its administrator can turn it on. |
| This device can't reach the gateway “…” by itself | Check the VPN or network of this device. If another gateway reaches it, choose that one under **Connect through…** in the gateway's **⋮** menu. |
| This server is set to connect through a gateway, but its network has none left | The gateway was deleted, perhaps on another of your devices. If this device reaches the server, press **Edit** and choose **Directly** under **Connect through**; else choose a gateway on the **Gateways** page. |
| “…” couldn't reach this server | The gateway is fine, but the address or port isn't reachable from there. Enter the address as that server knows it. |
| This key is protected by a passphrase | Import the key again and enter its passphrase. |
| That port is already in use | Another program, or another KobriSH window, uses that tunnel port. Choose another one. |
| Host key changed! | See [The first connection](#the-first-connection). |
| This sync code doesn't open the file | Copy the code again from **Show sync code** on a device that already syncs. |
| No device shows up over Wi-Fi | Check that both are on the same Wi-Fi, then type the address shown on the other device. Some public and office networks keep devices apart. |
| The other device chose another option | One device must use **Add a device over Wi-Fi** (the one that already syncs) and the other **Join a nearby device over Wi-Fi**. A device that already syncs can't join another sync: turn its sync off first. |
| The other device couldn't be verified | It isn't part of this sync. Pair it with **Add a device over Wi-Fi** first. |

If the connection drops, the files, terminals and an open editor stay on the screen while KobriSH reconnects by
itself, for as long as it takes. **Retry** tries at once.

- On a computer, a server that doesn't answer (a VPN that went down, for example) isn't given up at once. If the network
  returns soon with the same address, what was running in the terminals usually goes on as if nothing had happened.
- Otherwise each terminal keeps its output and goes on with a new shell in the same folder. A command that only shows
  something, such as `tail -f`, `journalctl -f`, `docker logs -f` or `htop`, runs again by itself. Any other command is typed
  for you and waits for **Enter**, so nothing is changed twice by accident. The command is only kept in memory.
- The last command can be told with bash 5.1 or later, zsh and other shells that mark their prompt. With an older shell, or for
  what was typed inside another program (`ssh`, `mysql`), start it again yourself.
