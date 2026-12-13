// Command techo5-mira is Mira's add-on for TECHO5 devices: while Mira cooks with someone, it shows
// the running recipe on the device's screen, as a page of its own and a card over the clock, and
// passes taps on it back to Home Assistant, where Mira takes them as if they were said
// (Mira's docs/spec/techo5-cooking.md).
//
// Mira reaches it through Home Assistant: the action esphome.<device>_addon_command with the commands
// cook (the whole state, after every change of the recipe's plan) and cook_end. Its taps go onto Home
// Assistant's bus as esphome.techo5_addon with addon "techo5-mira", name "tap" and an action.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	for {
		err := run(ctx, log)
		if ctx.Err() != nil {
			return
		}
		// The daemon went away (restarting, say): connect again after a pause.
		log.Warn("connection to the device ended; connecting again in 5 s", "err", err)
		if sleepReal(ctx, 5*time.Second) != nil {
			return
		}
	}
}

// device is what the add-on uses of the daemon's client, so the loop can be tested without one.
type device interface {
	ReplyCommand(ctx context.Context, call uint64, ok bool, text string) error
	Fire(ctx context.Context, name string, data map[string]string) error
	SetScene(ctx context.Context, on string, root api.Block) error
	OpenScreen(ctx context.Context) error
	PutImage(ctx context.Context, name string, b []byte) (api.ImageBudget, error)
	HoldAwake(ctx context.Context, d time.Duration) (api.Awake, error)
	RenewAwake(ctx context.Context, handle string, d time.Duration) (api.Awake, error)
	ReleaseAwake(ctx context.Context, handle string) error
	CloseScreen(ctx context.Context) error
	ClearCard(ctx context.Context) error
	PatchScene(ctx context.Context, on, id string, with api.Block) error
	PlaySound(ctx context.Context, name string) error
}

func run(ctx context.Context, log *slog.Logger) error {
	c, err := api.Dial(ctx, "")
	if err != nil {
		return err
	}
	defer c.Close()
	w := c.Welcome().Device
	log.Info("connected", "device", w.Family, "version", w.Version, "language", w.Language)
	a := newAddon(c, log, wordsFor(w.Language), loader{client: http.DefaultClient, sleep: sleepReal})
	screen := c.WatchScreen()
	a.ready(ctx)
	for {
		select {
		case <-ctx.Done():
			a.release(context.Background())
			return ctx.Err()
		case <-c.Done():
			return c.Err()
		case ev := <-c.Events():
			if ev.Event == api.EventCommand {
				var cmd api.CommandEvent
				if err := ev.Decode(&cmd); err != nil {
					log.Warn("a command that does not read", "data", string(ev.Data), "err", err)
					continue
				}
				a.command(ctx, cmd)
			}
		case ev := <-screen:
			a.screen(ctx, ev)
		case p := <-a.pictures:
			a.picture(ctx, p)
		case <-a.gone:
			a.goAway(ctx)
		case <-a.held:
			a.unhold(ctx)
		}
	}
}

// loaded is a picture's download as it ended.
type loaded struct {
	url string
	b   []byte
	err error
}

// addon is the add-on's state; one loop (run) works on it, and downloads report back to it on
// pictures.
type addon struct {
	c   device
	log *slog.Logger
	w   words
	ld  loader

	cur        Cooking
	url        string // the picture the page wants
	hasPicture bool   // that picture is on the device
	cancelLoad context.CancelFunc
	pictures   chan loaded
	awake      string // the keep-awake handle while cooking

	// after starts the wait after the end (time.After; a test's own channel in tests); gone is that
	// wait while it runs, nil otherwise.
	after func(time.Duration) <-chan time.Time
	gone  <-chan time.Time
	// held is the safety net while a tap waits for Mira's answer (Mira's spec, decision 16): taps are
	// not taken until the next cook or cook_end, or until it fires; nil while taps are taken.
	held <-chan time.Time
}

func newAddon(c device, log *slog.Logger, w words, ld loader) *addon {
	a := &addon{c: c, log: log, w: w, ld: ld, pictures: make(chan loaded, 1),
		after: time.After} // real time: how long the last words stay, no signal says they were read; and the tap's safety net, no signal says no answer will come

	a.ld.tried = func(url string, try int, err error, wait time.Duration) {
		log.Info("the recipe's picture did not load; trying again", "url", url, "try", try, "err", err, "wait", wait)
	}
	return a
}

func (a *addon) command(ctx context.Context, cmd api.CommandEvent) {
	var err error
	switch cmd.Command {
	case "cook":
		err = a.cook(ctx, cookingOf(cmd.Args))
	case "cook_end":
		err = a.end(ctx, str(cmd.Args, "text"))
	default:
		err = fmt.Errorf("no command %q", cmd.Command)
	}
	if err != nil {
		a.log.Warn("command failed", "command", cmd.Command, "err", err)
	}
	if cmd.Call == 0 {
		return
	}
	text := "ok"
	if err != nil {
		text = err.Error()
	}
	if rerr := a.c.ReplyCommand(ctx, cmd.Call, err == nil, cut(text, 1000)); rerr != nil {
		a.log.Warn("could not answer a command", "command", cmd.Command, "err", rerr)
	}
}

func str(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

func num(args map[string]any, k string) int {
	f, _ := args[k].(float64)
	return int(f)
}

func cookingOf(args map[string]any) Cooking {
	c := Cooking{Title: str(args, "title"), Picture: str(args, "picture"), Servings: num(args, "servings"),
		Base: num(args, "base"), Step: num(args, "step"), Steps: num(args, "steps"), Text: str(args, "text")}
	if ing := strings.TrimSpace(str(args, "ingredients")); ing != "" {
		c.Ingredients = strings.Split(ing, "\n")
	}
	return c
}

// cook shows the state Mira sent: the page and the card at once, the picture once it has loaded (a
// download of its own, so the command is answered within the 4 seconds Home Assistant waits), and
// asks for the page to come up, which a command allows for 5 seconds.
func (a *addon) cook(ctx context.Context, c Cooking) error {
	if c.Picture != a.url {
		a.url, a.hasPicture = c.Picture, false
		if a.cancelLoad != nil {
			a.cancelLoad()
			a.cancelLoad = nil
		}
		if c.Picture != "" {
			lctx, cancel := context.WithCancel(ctx)
			a.cancelLoad = cancel
			go func(url string) {
				b, err := a.ld.load(lctx, url)
				select {
				case a.pictures <- loaded{url: url, b: b, err: err}:
				case <-lctx.Done():
				}
			}(c.Picture)
		}
	}
	a.cur = c
	a.gone = nil // cooking again: the page and the card stay
	a.held = nil // Mira answered: the page is drawn anew, taps are taken again
	if err := a.c.SetScene(ctx, api.OnPage, Page(c, a.w, a.hasPicture)); err != nil {
		return fmt.Errorf("the page: %w", err)
	}
	if err := a.c.SetScene(ctx, api.OnCard, Card(c, a.w)); err != nil {
		return fmt.Errorf("the card: %w", err)
	}
	a.keepAwake(ctx)
	if err := a.c.OpenScreen(ctx); err != nil {
		// busy: something more pressing is up, or the owner just put the page away; the card shows it.
		a.log.Info("the page was not brought up", "err", err)
	}
	return nil
}

// picture puts a loaded picture on the device and draws the page with it, if the page still wants
// it; one that did not load leaves the page without it.
func (a *addon) picture(ctx context.Context, p loaded) {
	if p.url != a.url {
		return // the recipe changed meanwhile
	}
	a.cancelLoad = nil
	if p.err != nil {
		a.log.Warn("the recipe's picture does not load; the page goes without it", "url", p.url, "err", p.err)
		return
	}
	if _, err := a.c.PutImage(ctx, imageName, p.b); err != nil {
		a.log.Warn("the device refused the recipe's picture; the page goes without it", "url", p.url, "bytes", len(p.b), "err", err)
		return
	}
	a.hasPicture = true
	if err := a.c.SetScene(ctx, api.OnPage, Page(a.cur, a.w, true)); err != nil {
		a.log.Warn("the page with the picture was refused", "err", err)
	}
}

// endShown is how long the last words stay before the page and the card go away (Mira's spec,
// decision 9).
const endShown = 10 * time.Second

// end shows the last words and lets the screen sleep again; after endShown, goAway puts the page away
// and takes the card from over the clock, unless cooking starts again before.
func (a *addon) end(ctx context.Context, text string) error {
	if text == "" {
		text = "✓"
	}
	a.cur.End = text
	a.held = nil
	if err := a.c.SetScene(ctx, api.OnPage, Page(a.cur, a.w, a.hasPicture)); err != nil {
		return fmt.Errorf("the page: %w", err)
	}
	if err := a.c.SetScene(ctx, api.OnCard, Card(a.cur, a.w)); err != nil {
		return fmt.Errorf("the card: %w", err)
	}
	a.release(ctx)
	a.gone = a.after(endShown)
	return nil
}

// goAway puts the page away and takes the card from over the clock, once the last words have been up
// for endShown. A call the device refuses is written; nothing else is tried, and the owner can still
// put either away by hand.
func (a *addon) goAway(ctx context.Context) {
	a.gone = nil
	if err := a.c.CloseScreen(ctx); err != nil {
		a.log.Warn("could not put the page away after the end; it stays until put away by hand", "err", err)
	}
	if err := a.c.ClearCard(ctx); err != nil {
		a.log.Warn("could not take the card away after the end; it stays until swiped away", "err", err)
	}
	a.cur = Cooking{}
	a.log.Info("the end went away: page put away, card taken")
}

const awakeFor = 30 * time.Minute

func (a *addon) keepAwake(ctx context.Context) {
	if a.awake != "" {
		if _, err := a.c.RenewAwake(ctx, a.awake, awakeFor); err == nil {
			return
		}
		a.awake = "" // ended by itself (its time ran out): a new one
	}
	h, err := a.c.HoldAwake(ctx, awakeFor)
	if err != nil {
		a.log.Warn("could not keep the screen awake", "err", err)
		return
	}
	a.awake = h.Handle
}

func (a *addon) release(ctx context.Context) {
	if a.awake == "" {
		return
	}
	if err := a.c.ReleaseAwake(ctx, a.awake); err != nil {
		a.log.Info("letting the screen go", "err", err)
	}
	a.awake = ""
}

// ready tells Mira that the add-on is connected and shows nothing, so a running cooking is sent again
// (Mira's spec, decision 12). Refused (Home Assistant not reached yet, as while the device boots), it is
// only written: the next change of the plan brings the page back.
func (a *addon) ready(ctx context.Context) {
	if err := a.c.Fire(ctx, "ready", map[string]string{}); err != nil {
		a.log.Warn("could not tell Home Assistant that the add-on is ready; the page comes with the next step", "err", err)
		return
	}
	a.log.Info("ready passed on")
}

// heldAtMost is how long a tap waits for Mira's answer before taps are taken again: the safety net
// when Mira is not running or the tap was lost (Mira's spec, decision 16).
const heldAtMost = 30 * time.Second

// screen passes a tap on Back, End, Next or the servings on to Home Assistant as an event. The tap is
// answered at once (Mira's spec, decision 16): an hourglass on the tapped button, the device's tick,
// and no further tap until Mira draws the page anew.
func (a *addon) screen(ctx context.Context, ev api.ScreenEvent) {
	data := map[string]string{}
	button := ""
	switch {
	case ev.Event == api.EventTouch && (ev.Touch.ID == idNext || ev.Touch.ID == idBack || ev.Touch.ID == idEnd):
		data["action"] = ev.Touch.ID
		button = ev.Touch.ID
	case ev.Event == api.EventChange && ev.Change.ID == idServings:
		n, ok := ev.Change.Number()
		if !ok {
			return
		}
		data["action"] = idServings
		data["value"] = fmt.Sprint(int(n))
	default:
		return
	}
	if a.held != nil {
		a.log.Info("a tap while the last one waits for Mira's answer; it is not passed on", "tap", data)
		return
	}
	a.held = a.after(heldAtMost)
	if button != "" {
		if err := a.c.PatchScene(ctx, api.OnPage, button, api.Button(button, "", iconWaiting)); err != nil {
			a.log.Warn("could not put the hourglass on the tapped button", "button", button, "err", err)
		}
	}
	if err := a.c.PlaySound(ctx, "tick"); err != nil {
		// busy in quiet hours, rate_limited faster than one a second: the hourglass shows anyway.
		a.log.Info("the tap's tick was not played", "err", err)
	}
	if err := a.c.Fire(ctx, "tap", data); err != nil {
		a.log.Warn("could not pass a tap on to Home Assistant; it is lost, taps are taken again", "tap", data, "err", err)
		a.unheld(ctx)
		return
	}
	a.log.Info("tap passed on", "tap", data)
}

// unhold takes taps again when Mira did not answer a tap within heldAtMost.
func (a *addon) unhold(ctx context.Context) {
	a.log.Warn("no answer from Mira to the tap; taps are taken again", "waited", heldAtMost)
	a.unheld(ctx)
}

// unheld takes taps again and draws the page without the hourglass.
func (a *addon) unheld(ctx context.Context) {
	a.held = nil
	if err := a.c.SetScene(ctx, api.OnPage, Page(a.cur, a.w, a.hasPicture)); err != nil {
		a.log.Warn("could not draw the page without the hourglass", "err", err)
	}
}
