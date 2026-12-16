# Mira for TECHO5

A [TECHO5](https://github.com/HuskerMinion/techo5) add-on for [Mira](https://github.com/miraassist/mira),
the voice assistant for Home Assistant. While Mira cooks with you, the kitchen's Echo Show shows the
recipe: the current step in large letters, how far along you are, the servings and the ingredients, with
**Back** (‹), **End** (■) and **Next** (›) to tap. A tap does what the words would do: tapping **Next** is saying
"next" to that device, **End** is saying "stop cooking", and Mira answers there. A tap is answered at once:
an hourglass on the button and a short tick, and the page takes no further tap until Mira has answered (30
seconds at the most). When the page is put
away, a card over the clock keeps the step in view. When cooking ends, the last words stay for 10
seconds; then the page is put away and the card is gone.

The page belongs to Mira's cooking: it comes up when Mira starts or moves on in a recipe, and has no tile
in the Add-ons tab of its own.

## What it needs

- An Echo Show or Echo Spot running TECHO5 with the add-on API's screen (tested on an Echo Show 5 with
  TECHO5 v1.6.66).
- The device added to Home Assistant, as every TECHO5 device is (ESPHome). Mira calls the add-on
  through the device's own action, so **Allow the device to perform Home Assistant actions** is not
  needed.
- A Mira service with the cooking page ([Mira's spec](https://github.com/miraassist/mira-app/blob/main/docs/spec/techo5-cooking.md)).
  Without the add-on, Mira shows a picture card per step as before.

## How it works

Mira talks to the add-on through Home Assistant, never directly:

| Way | What |
|---|---|
| Mira → add-on | the action `esphome.<device>_addon_command` with `addon: techo5-mira`: `cook` (title, picture, servings, the recipe's servings, the step, the number of steps, the step's words, the ingredients), sent after every change of the recipe's plan, and `cook_end` (the last words) |
| add-on → Mira | the event `esphome.techo5_addon` with `addon: techo5-mira`, `name: tap`, `action: next`, `end`, `back` or `servings` (with `value`); `name: ready` once it is connected, so Mira sends a running cooking again |

## What it does on the device

- Draws its page on the whole screen (`screen.full`: the recipe's name is its title, in place of a
  name bar) and its card through TECHO5's add-on API; keeps the screen awake for 30 minutes from
  each step and lets it sleep when cooking ends; 10 seconds after the end it puts the page away and
  takes the card from over the clock.
- Downloads the recipe's picture (http or https, at most 256 KB, 10 s a try; a lost connection, a timeout,
  a 429 or a 5xx is tried again up to three times in all) and keeps it in memory only.
- Reads nothing else: no microphone, no files, no Home Assistant entities. Listens on no port. Writes
  nothing to storage; its log goes to stdout.

## Building

```sh
./build.sh                         # bin/techo5-mira-arm, bin/techo5-mira-arm64, addon.json, SHA256SUMS
go tool mkcatalog -manifest addon.json   # checks addon.json as a device does
go test ./...
```

Releases are built by CI from a `vX.Y.Z` tag, with build provenance attestations:

```sh
sha256sum -c SHA256SUMS
gh attestation verify techo5-mira-arm --repo miraassist/mira-techo5 --source-ref refs/tags/<tag>
```

## License

MIT
