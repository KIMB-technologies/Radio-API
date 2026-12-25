# Radio Emulator

The Radio Emulator is a small command-line program that behaves like an internet radio. Use it to test your Radio-API server without a real radio, or to find out why your radio does not work.

- It acts as an older radio (XML API, over HTTP) or as a newer radio (JSON API, over HTTPS).
- It connects to your Radio-API directly, or through your DNS server, as a radio does.
- It shows the menu of the radio, every request with its answer, and the problems a radio would have with them.
- It works with the Go version and the [PHP version](#php-version) of Radio-API.

## Get the emulator

Download the file for your system from the newest [release of the Go version](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22). You need this file also if you run the PHP version of Radio-API.

| System | File |
| --- | --- |
| Linux (amd64) | `radio-emulator-linux-amd64` |
| macOS (Apple silicon) | `radio-emulator-darwin-arm64` |
| Windows (amd64) | `radio-emulator-windows-amd64.exe` |

The examples below call the file `radio-emulator`. On Linux and macOS, rename it and make it executable:

```sh
mv radio-emulator-linux-amd64 radio-emulator
chmod +x radio-emulator
```

macOS may block the first start of a downloaded program. Allow it in the system settings under *Privacy & Security* or via `xattr -c radio-emulator`.

For another system, build it from the source, see [Development.md](Development.md#radio-emulator).

## Quick start

Give the emulator the address of your Radio-API, or of your DNS server:

```sh
# older radio (XML), connects to the server directly
./radio-emulator http://192.168.1.10

# newer radio (JSON), connects to the server directly
./radio-emulator https://192.168.1.10

# as a real radio: ask this DNS server for the address of Radio-API
./radio-emulator 192.168.1.1
./radio-emulator 192.168.1.1 -radio json
```

This opens the [interactive view](#interactive-view), where you move through the menu as on a radio. To run an automatic test instead, add `-run-test`.

| Address | Meaning |
| --- | --- |
| `http://…` | Radio-API server, tested as an XML radio |
| `https://…` | Radio-API server, tested as a JSON radio. Certificates are not checked, as on the real radios |
| IP address only | DNS server, tested as an XML radio, or as a JSON radio with `-radio json` |

The server can be given by IP address or by name, and with a port if it does not use 80 or 443, e.g. `http://127.0.0.1:8080`. With an IP address, the emulator sends the host names of the real radios (`hama.wifiradiofrontier.com` or `airable.wifiradiofrontier.com`). With a name, it sends this name.

The computer that runs the emulator must be allowed to use the server (`ALLOWED_DOMAIN`, or `CONF_ALLOWED_DOMAIN` in the PHP version).

## Find a problem

Go through these steps with the kind of radio you have. The examples are for an XML radio; for a JSON radio use `https://` and `-radio json`.

1. **Test the server:** `./radio-emulator http://<IP of Radio-API>`  
	If this fails, the problem is in Radio-API, its ports or the reverse proxy. The radios always use port 80 (XML) and port 443 (JSON).
2. **Test the DNS server:** `./radio-emulator <IP of the DNS server>`  
	If step 1 works and this fails, the DNS server does not send the radio to your Radio-API.
3. **Check the radio:** if both work, the radio itself is the difference. Check that the DNS server is set in the network settings of the radio, and that the radio is allowed to use Radio-API (`ALLOWED_DOMAIN`).

| The emulator says | Likely reason |
| --- | --- |
| `Do you really want to run against the real server?` | The names of the radio lead to the original service, not to your Radio-API. In step 2 this means that the DNS redirect does not work. See [Real servers](#real-servers) |
| `connection refused`, or a timeout | Wrong address or port, or a firewall |
| `the answer has status 403 Forbidden` | The address of your computer is not in `ALLOWED_DOMAIN` |
| `the stream could not be reached` | The menu works, but the station or podcast is offline, or its address is wrong |
| `… is https; the XML radio does not support HTTPS` | A stream or logo has an https address. For a stream, turn on the proxy of the station or podcast |

## Interactive view

The left side shows what the radio shows. The right side shows the checks (errors, warnings and notes) and the requests behind the page.

| Key | Action |
| --- | --- |
| `↑` `↓` | move in the list |
| `Enter` | open the selected entry |
| `Backspace`, `←` or `Esc` | go back |
| `Tab` | switch between the left and the right side |
| `n` / `p` | next / previous request of this page |
| `PgUp` / `PgDn` | scroll the right side |
| `r` | load the list again |
| `q` | quit |

Opening a station or an episode checks its stream and its logo. The emulator does not play the audio.

## Automatic test

`-run-test` walks through the menu by itself, opens some stations and episodes, and prints the result as text:

```sh
./radio-emulator http://192.168.1.10 -run-test
```

```
ok   start page
ok   directory "Podcast"
ok   directory "Radio stations"
ok   directory "Radio-Browser"
ok     sub-directory "Countries"
ok     back to "Radio-Browser"
…
0 failed check(s), 7 warning(s)
```

- `FAIL`: a radio would have a problem here.
- `warn`: unusual, but a radio usually works with it. Empty lists and pages without a way back give warnings, so a new server has some.

Add `-v` to print every request with its answer. This output is useful in a bug report, but first remove the `mac`, `rid` and `radio_token` values and private links of your stations.

The exit code is 0 if no check failed, 1 if a check failed, and 2 if the emulator could not run (wrong arguments, or it stopped before the [real servers](#real-servers)).

## The identity of the emulator

A radio identifies itself by its MAC (XML) or its RID (JSON). The emulator makes a random one of each on its first start and keeps them, so Radio-API sees it as a new radio of its own, with its own GUI code.

A new radio has no stations. To test with stations, use the code from the entry `GUI-Code: …` of the menu:

- Go version: claim the emulator with the code in the Web UI (`/app/`), then add stations.
- PHP version: log in with the code at `/gui/`, then add stations.

To see the content of your real radio, use its identity: `-mac <MAC>` for an XML radio, or `-rid <RID>` for a JSON radio. The MAC has 28 to 40 lowercase hex digits, the RID 10 to 20 uppercase letters and digits. The emulator then acts as this radio, so the episodes and stations it opens count as played there.

## Options

The options can come before or after the address. `-h` lists them.

| Option | Meaning |
| --- | --- |
| `-radio xml\|json` | the kind of radio, for a DNS server (default `xml`) |
| `-lang en\|de` | language of the menu (default `en`) |
| `-run-test` | run the automatic test |
| `-script <file>` | run your own [script](#scripts) instead of the automatic test |
| `-v` | print every request, for `-run-test` and `-script` |
| `-mac <MAC>`, `-rid <RID>` | use this identity, for this run only |
| `-identity <file>` | keep the identity in this file. `-h` shows the default |
| `-allow-real` | do not ask before using the real servers |

## PHP version

The emulator can also test an installation of the PHP version of Radio-API. Use the [steps above](#find-a-problem) with the interactive view: **if you can move through the menu and open your stations, your setup should be good to go.**

The emulator is made for the Go version and is stricter than the radios, so the PHP version gives messages that you can ignore:

| Message | Meaning |
| --- | --- |
| `… item(s) point to <host>, but the radio asked <other host>` | The PHP version builds its links from `CONF_DOMAIN` (or `CONF_RADIO_DOMAIN`). This is fine if the host in the message is your Radio-API and the radio can reach it |
| `… points to an http URL (…); the radio's API uses HTTPS` | JSON radio only: the links use the scheme of `CONF_DOMAIN` |
| `… has the url …, but the radio requests the path of its id` | JSON radio only: the PHP version uses other links for stations and episodes. This is shown as an error, so `-run-test` reports failed checks |

Look at other errors, above all if a page does not open: `request failed`, `login check failed`, `the answer has status …`, or `the answer is not …`.

If `<host>` in the first message is wrong, for example `localhost` or an old name, correct `CONF_DOMAIN`. The radio follows these links and would not reach your server.

## Real servers

The names of the radios belong to the original service. Before the emulator sends a request, it checks whether it would reach this service instead of your Radio-API, and asks:

```
Do you really want to run against the real server? [y/N]
```

Answer `n` if you want to test your own server. The question usually means that the DNS server does not redirect the names, which is normal for a router without special settings.

For this check, the emulator compares the address it would use with the answer of the public DNS server `8.8.8.8`. It sends only DNS queries. If the check is not possible, it prints a note and goes on. Without a terminal, the emulator cannot ask and stops; `-allow-real` runs it anyway.

## Scripts

With a script, you can test exactly the entries you care about, again and again. It is a text file with one command per line:

```
# my-test.emu
start
open "Radio stations"
expect item "My Station"
open "My Station"
expect no errors
back
```

```sh
./radio-emulator http://192.168.1.10 -script my-test.emu
```

| Command | Meaning |
| --- | --- |
| `start` | open the start page; needed first, except before `walk` |
| `walk` | the automatic test of `-run-test` |
| `open "Radio"` | open the entry with this title |
| `open 3` | open the third entry |
| `open first station` | open the first entry of a kind: `dir`, `station`, `episode` or `play` (station or episode) |
| `back` | go back to the previous list |
| `refresh` | load the list again |

| Check | Passes if |
| --- | --- |
| `expect no errors` | the page, its stream and its logo have no error |
| `expect no warnings` | they have no error and no warning |
| `expect listing`, `expect detail` | the page is a list, or a station or episode |
| `expect title "Start"` | the page has this title |
| `expect item "Radio"` | the list has an entry with this title |
| `expect item 2 "Jazz"` | the second entry has this title |
| `expect items 3` | the list has three entries |
| `expect previous`, `expect no previous` | the page has a way back, or has none |
| `expect stream "audio/mpeg"` | the stream has this type |

- Titles are in quotes. Everything after a `#` is a comment, except in quotes.
- Entries are named by title or position, so one script can work for both kinds of radio. On an XML radio, the entry to go back is the first entry of a list and counts for positions and `expect items`; a JSON radio has no such entry.
- The title of an unread episode starts with `*`, e.g. `open "*Episode A"`.
- If a line is wrong, nothing runs and the emulator names the line.
- If a step fails, the checks after it are skipped until the next step.
