# Silo Plex Artwork Import

A Silo admin plugin that brings each movie's and show's Plex poster, backdrop and logo into Silo, and keeps them up to date.

## Where the artwork goes

- **Internal**: the plugin fetches the art from Plex and uploads it into Silo's own storage. Nothing is written beside your media. It remembers what it uploaded, so later runs only send art that is new or changed in Plex.
- **External**: a separate exporter writes `poster.jpg`, `backdrop.jpg` and `logo.png` beside your media, and the plugin makes Silo re-read every library to pick them up. The plugin cannot write into media folders itself.
- **Both**: the External re-read, then the Internal upload.

## Keeping up to date

With Internal or Both, and "Keep Silo's artwork up to date automatically" ticked, the plugin uploads changed art:

- as soon as Plex reports a change, through Plex's notification stream, once Plex has been quiet for 20 seconds,
- after each Silo library scan, for that library,
- when Silo starts,
- in an hourly check. The schedule can be changed in Silo's scheduled tasks.

The page shows what is running, how far it has got, and the recent runs, including automatic ones.

## Install

1. Download the binary for your Silo server from the [latest release](https://github.com/poweredbyporkers/silo-plex-artwork-import/releases/latest): `plugin-linux-amd64` for most servers, `plugin-linux-arm64` for ARM. `checksums.txt` lists each file's SHA-256, and `plugin.sigstore.json` is the signed build provenance.

   Or build it yourself, for example for Linux on amd64:

   ```sh
   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o dist/silo-plex-artwork-import .
   ```

   Go 1.26 or newer is needed.

2. In Silo, go to Admin, Integrations, Plugins, install from a file, and pick the binary. Silo marks it Unverified, because it is not in a Silo catalog yet.
3. Open the plugin, then Amelia Plex Artwork Import from its menu. Enter the Silo address (filled in automatically when the plugin can reach it), a Silo admin API key, the Plex address and the Plex owner token, and press Save. Save checks that Silo and Plex both accept them.
4. Choose where the artwork goes, press Plan to see what would change, then Apply.

The page and its settings are for Silo administrators only. Keys are kept in Silo's encrypted plugin storage and are never sent back to the browser.

## Shared code

The Plex and Silo clients, matching, upload step and plugin plumbing live in [silo-plugin-common](https://github.com/poweredbyporkers/silo-plugin-common).

## Releasing

Bump `version` in `manifest.json`, commit to `main`, then push a matching tag, for example `v0.3.2`. GitHub Actions runs Silo's shared plugin release workflow, which builds every platform, signs the binaries and publishes the release.
