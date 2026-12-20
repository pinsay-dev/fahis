# Fahis TV demo (demo-web)

This demo is a static web page (plain HTML, CSS and JavaScript, with no build tool and no framework). It serves as a
model of the DOM for Tizen and webOS TV apps. The page loads no resources from the internet and no external fonts.

## What the demo covers

- Cards navigated with the directional pad (DPAD) by their physical position on screen, laid out in a grid of 3 columns
  and 2 rows.
- Right-to-left (RTL) layout with Arabic as the default language, and a switch to English (LTR).
- Two inputs: a name field whose text is echoed as you type, and a masked PIN field.
- An "Overflow defect" button that toggles between a normal state and a state where text overflows its box, for
  testing how the overflow is detected.
- The last key code pressed, the card selected with the Enter key, and the BACK key counter.
- `#last-key-name` shows the last key's `key` name (e.g. `MediaPlay`).

## Running

Open the file `index.html` in a browser directly. The demo runs from `file://` without a server.

### URL parameters

- `lang=en`: start in English. The default is Arabic.
- `defects=overflow`: start with the overflow defect on. The default is off.

Example: `index.html?lang=en&defects=overflow`

## Key codes

| Key | Code (keyCode) |
|---|---|
| Arrow keys: left, up, right, down | 37, 38, 39, 40 |
| Enter | 13 |
| BACK on Tizen | 10009 |
| BACK on webOS | 461 |

## Packaging

The packaging files are in `packaging/`. Copy the matching configuration file next to `index.html`, then package and
sign the app with the vendor's own CLI that you install yourself. Fahis does not bundle or redistribute these tools.

- Tizen: copy `packaging/tizen/config.xml` next to `index.html`, then run `tizen package -t wgt`.
- webOS: copy `packaging/webos/appinfo.json` next to `index.html`, then run `ares-package`.

## Test limits

DOM tests do not cover native overlays or OS dialogs (SPEC §5.6).
